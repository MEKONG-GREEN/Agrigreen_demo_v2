package app

// NDC-ANCHOR-SERVICE (#316, ADR-0061 mục 2 bước 1–3, bổ sung 30/11) trên PostgreSQL thật, vai r_party như gốc lắp ráp:
// tài khoản dịch vụ App KN tạo neo tạm (created_by = kn, khóa idempotency), tra theo MST, trùng MST → 409 kèm
// existing_anchor_id; tài khoản dịch vụ App HTX tra MST và nhận quyền; mỗi lời gọi một dòng vết kiểm toán; mỗi vai không
// gọi được use case khác; nhận quyền phát đúng một sự kiện pf.party.htx_anchor.claimed; feed htx_anchor_claims khớp hợp đồng.

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/contracts/integration"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/anchor/domain"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/anchor/store"
	partyport "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/port"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/authz"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/ids"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/problem"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/tenant"
)

// sqlRegistrar đóng vai pf/party: tạo Nút HTX (dưới parent_ref) + hồ sơ bằng SQL, một Nút mỗi khóa (đường thật kiểm ở
// tests/e2e).
type sqlRegistrar struct {
	f    *fx
	refs map[string]uuid.UUID
	got  []partyport.CooperativeRegistration
}

func (r *sqlRegistrar) RegisterCooperative(_ context.Context, in partyport.CooperativeRegistration) (uuid.UUID, error) {
	r.got = append(r.got, in)
	if ref, ok := r.refs[in.IdemKey]; ok {
		return ref, nil
	}
	ref := ids.New()
	var parent *uuid.UUID // Nút HTX đứng độc lập (MKG, #329) → parent_ref NULL
	if in.ParentRef != uuid.Nil {
		parent = &in.ParentRef
	}
	r.f.exec(`INSERT INTO pf_party.org (tenant_id, ref, kind, code, name, admin_unit_code, parent_ref, last_event_id, last_seq)
	  VALUES ($1, $2, 'cooperative', $3, $4, $5, $6, gen_random_uuid(), 1)`, r.f.tid, ref, "H"+ref.String()[24:], in.Name, in.CommuneCode, parent)
	var tax *string
	if in.TaxCode != "" {
		tax = &in.TaxCode
	}
	r.f.exec(`INSERT INTO pf_coop.cooperative (tenant_id, org_ref, tax_code) VALUES ($1, $2, $3)`, r.f.tid, ref, tax)
	r.refs[in.IdemKey] = ref
	return ref, nil
}

// svcAccount là token client credentials của bộ nối App KN: chỉ vai kn_anchor_sync, không MFA.
// htxAccount là token client credentials của hệ HTX: chỉ vai htx_anchor_sync, không MFA.
func (f *fx) htxAccount() (context.Context, uuid.UUID) {
	actor := ids.New()
	p := authz.Principal{ActorRef: actor, TenantID: f.tid, Roles: []string{partyport.RoleHTXAnchorSync}}
	return tenant.WithID(authz.WithPrincipal(context.Background(), p), f.tid), actor
}

// org_ref là Nút công tác (TTKN tỉnh) của tài khoản dịch vụ.
func (f *fx) svcAccount() (context.Context, uuid.UUID, uuid.UUID) {
	actor, org := ids.New(), ids.New()
	f.exec(`INSERT INTO pf_party.org (tenant_id, ref, kind, code, name, admin_unit_code, last_event_id, last_seq)
	  VALUES ($1, $2, 'ttkn_province', $3, 'TTKN tỉnh', '30', gen_random_uuid(), 1)`, f.tid, org, "T"+org.String()[24:])
	p := authz.Principal{ActorRef: actor, TenantID: f.tid, OrgRef: org, Roles: []string{partyport.RoleAnchorSync}}
	return tenant.WithID(authz.WithPrincipal(context.Background(), p), f.tid), actor, org
}

// manualReason là lý do thao tác tay bắt buộc khi quản trị lập HTX tạm thay MKG qua Admin API (#329).
const manualReason = "MKG chưa nối tài khoản dịch vụ, lập tay"

// mkgAccount là token client credentials của MKG (#329): chỉ vai mkg_anchor_sync, không MFA; mang org_ref = Nút MKG để
// kiểm lời gọi vẫn chạy không gắn Nút (phạm vi MKG là cả tenant).
func (f *fx) mkgAccount(roles ...string) (context.Context, uuid.UUID) {
	actor, org := ids.New(), ids.New()
	f.exec(`INSERT INTO pf_party.org (tenant_id, ref, kind, code, name, last_event_id, last_seq)
	  VALUES ($1, $2, 'mkg', $3, 'Mekong Green', gen_random_uuid(), 1)`, f.tid, org, "M"+org.String()[24:])
	p := authz.Principal{ActorRef: actor, TenantID: f.tid, OrgRef: org, Roles: append([]string{partyport.RoleMKGAnchorSync}, roles...)}
	return tenant.WithID(authz.WithPrincipal(context.Background(), p), f.tid), actor
}

type auditRow struct {
	Operation, Outcome string
	MST                *string
	AnchorID           *uuid.UUID
	Actor              uuid.UUID
	IdemKey            *string
}

func (f *fx) audit() []auditRow {
	f.t.Helper()
	rows, err := f.admin.Query(context.Background(), `SELECT operation, outcome, mst, anchor_id, actor_ref, idem_key
	  FROM pf_party.htx_anchor_connector_call WHERE tenant_id = $1 ORDER BY id`, f.tid)
	if err != nil {
		f.t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (auditRow, error) {
		var a auditRow
		err := r.Scan(&a.Operation, &a.Outcome, &a.MST, &a.AnchorID, &a.Actor, &a.IdemKey)
		return a, err
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return out
}

func (f *fx) count(q string, args ...any) int {
	f.t.Helper()
	var n int
	if err := f.admin.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		f.t.Fatalf("%s: %v", q, err)
	}
	return n
}

func TestConnectorCreateLookupAudit_NDC316(t *testing.T) {
	f := newFx(t)
	reg := &sqlRegistrar{f: f, refs: map[string]uuid.UUID{}}
	f.svc.Creator = reg
	ctx, actor, org := f.svcAccount()

	// Tạo neo tạm: created_by = kn cố định, Nút tạo qua cổng party không kèm người đại diện, MST chuẩn hóa.
	key := "kn-" + ids.New().String()
	in := ConnectorCreateInput{Name: "HTX Bộ nối", CommuneCode: "30001", MST: "1600 123-456", IdemKey: key}
	a, replayed, err := f.svc.ConnectorCreate(ctx, in)
	if err != nil || replayed || a.CreatedByKind != domain.CreatedByExtension || a.MST == nil || *a.MST != "1600123456" ||
		a.Status != domain.StatusProvisional || a.CreatedBy != actor {
		t.Fatalf("tạo neo tạm: %+v %v", a, err)
	}
	if len(reg.got) != 1 || reg.got[0].TaxCode != "1600123456" || reg.got[0].Representative != nil || reg.got[0].RepresentativeRef != uuid.Nil ||
		reg.got[0].IdemKey != "anchor-org:"+key || reg.got[0].ParentRef != org {
		t.Fatalf("đăng ký Nút: %+v", reg.got)
	}
	// Gọi lại cùng khóa idempotency → cùng neo, không neo/Nút thứ hai.
	again, replayed, err := f.svc.ConnectorCreate(ctx, in)
	if err != nil || !replayed || again.AnchorID != a.AnchorID {
		t.Fatalf("gọi lại: %+v %v", again, err)
	}
	if n := f.count(`SELECT count(*) FROM pf_party.htx_anchor WHERE tenant_id = $1`, f.tid); n != 1 || len(reg.refs) != 1 {
		t.Fatalf("gọi lại tạo trùng: %d neo, %d Nút", n, len(reg.refs))
	}
	// Trùng MST (khóa khác) → 409 kèm existing_anchor_id, không gọi bên tạo Nút.
	dup := in
	dup.IdemKey = "kn-" + ids.New().String()
	_, _, err = f.svc.ConnectorCreate(ctx, dup)
	p := problem.From(err)
	if p == nil || p.Code != ErrMSTTaken.Code || p.Status != 409 || p.Extra["existing_anchor_id"] != a.AnchorID.String() || len(reg.got) != 1 {
		t.Fatalf("trùng MST: %v", err)
	}
	// Thiếu khóa idempotency, MST sai dạng → lỗi, vẫn ghi vết.
	noKey := in
	noKey.IdemKey = ""
	if _, _, err := f.svc.ConnectorCreate(ctx, noKey); !errors.Is(err, problem.IdempotencyRequired) {
		t.Fatalf("thiếu khóa: %v", err)
	}
	// Tra theo MST (khoảng trắng/gạch) → đúng neo; không có → 404; sai dạng → 422.
	got, err := f.svc.ConnectorLookup(ctx, "1600-123 456")
	if err != nil || got.AnchorID != a.AnchorID || got.Confirmation != domain.ConfirmationUnconfirmed {
		t.Fatalf("tra MST: %+v %v", got, err)
	}
	if _, err := f.svc.ConnectorLookup(ctx, "1600999999"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("MST chưa có neo: %v", err)
	}
	wantCode(t, func() error { _, err := f.svc.ConnectorLookup(ctx, "12ab"); return err }(), ErrMSTMalformed.Code, "MST sai dạng")

	// Vết kiểm toán: một dòng mỗi lời gọi, theo thứ tự, người gọi là tài khoản dịch vụ.
	rows := f.audit()
	want := []struct{ op, outcome string }{
		{"create", "created"}, {"create", "replayed"}, {"create", ErrMSTTaken.Code}, {"create", problem.IdempotencyRequired.Code},
		{"lookup", "found"}, {"lookup", "not_found"}, {"lookup", ErrMSTMalformed.Code},
	}
	if len(rows) != len(want) {
		t.Fatalf("vết kiểm toán: %d dòng, muốn %d: %+v", len(rows), len(want), rows)
	}
	for i, w := range want {
		r := rows[i]
		if r.Operation != w.op || r.Outcome != w.outcome || r.Actor != actor {
			t.Fatalf("dòng %d: %+v, muốn %v", i, r, w)
		}
	}
	if rows[0].AnchorID == nil || *rows[0].AnchorID != a.AnchorID || rows[0].IdemKey == nil || *rows[0].IdemKey != key ||
		rows[0].MST == nil || *rows[0].MST != "1600123456" {
		t.Fatalf("dòng tạo: %+v", rows[0])
	}
	if rows[2].AnchorID == nil || *rows[2].AnchorID != a.AnchorID {
		t.Fatalf("dòng 409 phải trỏ neo đã có: %+v", rows[2])
	}
	if rows[6].MST != nil {
		t.Fatalf("MST sai dạng không được ghi: %+v", rows[6])
	}
	// Chỉ ghi thêm.
	if _, err := f.admin.Exec(context.Background(), `UPDATE pf_party.htx_anchor_connector_call SET outcome = 'found' WHERE tenant_id = $1`, f.tid); err == nil {
		t.Fatal("vết kiểm toán phải chặn UPDATE")
	}
}

func TestConnectorScopeOnly_NDC316(t *testing.T) {
	f := newFx(t)
	f.svc.Creator = &sqlRegistrar{f: f, refs: map[string]uuid.UUID{}}
	ctx, _, _ := f.svcAccount()
	a, _, err := f.svc.Create(f.kn(), CreateInput{OrgRef: f.coop(""), CreatedBy: domain.CreatedByExtension, MST: "0310000001", IdemKey: "s1"})
	if err != nil {
		t.Fatal(err)
	}
	forbidden := map[string]error{}
	_, _, forbidden["Create kn"] = f.svc.Create(ctx, CreateInput{OrgRef: f.coop(""), CreatedBy: domain.CreatedByExtension, IdemKey: "s2"})
	_, _, forbidden["Create mkg"] = f.svc.Create(ctx, CreateInput{CreatedBy: domain.CreatedByMKG, IdemKey: "s3",
		NewCooperative: &partyport.CooperativeRegistration{Name: "HTX", CommuneCode: "30001"}})
	_, forbidden["List"] = func() (int, error) { _, _, err := f.svc.List(ctx, store.Filter{}); return 0, err }()
	_, _, forbidden["Get"] = f.svc.Get(ctx, a.AnchorID)
	_, forbidden["AttachMST"] = f.svc.AttachMST(ctx, a.AnchorID, "0310000002", "s4")
	_, forbidden["Claim"] = f.svc.Claim(ctx, a.AnchorID, ClaimInput{AccountRef: ids.New(), VerifiedMST: "0310000001", VerificationRef: "CV-1", IdemKey: "s5"})
	_, forbidden["Backfill"] = f.svc.Backfill(ctx, true, 10)
	for name, err := range forbidden {
		if !errors.Is(err, problem.Forbidden) {
			t.Errorf("tài khoản dịch vụ gọi %s: %v", name, err)
		}
	}
	// Người dùng KN (không phải tài khoản dịch vụ) không dùng được bề mặt bộ nối.
	if _, _, err := f.svc.ConnectorCreate(f.as("kn_province_admin"), ConnectorCreateInput{Name: "HTX", CommuneCode: "30001", IdemKey: "s6"}); !errors.Is(err, problem.Forbidden) {
		t.Fatalf("vai KN gọi bộ nối: %v", err)
	}
	if _, err := f.svc.ConnectorLookup(f.as("kn_province_admin"), "0310000001"); !errors.Is(err, problem.Forbidden) {
		t.Fatalf("vai KN tra bộ nối: %v", err)
	}
	// Vai HTX không lập neo tạm; vai KN không nhận quyền; cả hai không gọi Admin API.
	hctx, _ := f.htxAccount()
	if _, _, err := f.svc.ConnectorCreate(hctx, ConnectorCreateInput{Name: "HTX", CommuneCode: "30001", IdemKey: "s7"}); !errors.Is(err, problem.Forbidden) {
		t.Fatalf("vai HTX lập neo tạm: %v", err)
	}
	if _, err := f.svc.ConnectorClaim(ctx, a.AnchorID, ClaimInput{AccountRef: ids.New(), VerifiedMST: "0310000001", VerificationRef: "CV-1", IdemKey: "s8"}); !errors.Is(err, problem.Forbidden) {
		t.Fatalf("vai KN nhận quyền: %v", err)
	}
	for name, err := range map[string]error{
		"Claim": func() error {
			_, err := f.svc.Claim(hctx, a.AnchorID, ClaimInput{AccountRef: ids.New(), VerifiedMST: "0310000001", VerificationRef: "CV-1", IdemKey: "s9"})
			return err
		}(),
		"Get": func() error { _, _, err := f.svc.Get(hctx, a.AnchorID); return err }(),
	} {
		if !errors.Is(err, problem.Forbidden) {
			t.Errorf("vai HTX gọi %s: %v", name, err)
		}
	}
	if n := f.count(`SELECT count(*) FROM pf_party.htx_anchor_connector_call WHERE tenant_id = $1`, f.tid); n != 0 {
		t.Fatalf("lời gọi bị chặn ở kiểm vai không phải lời gọi của tài khoản dịch vụ: %d dòng", n)
	}
}

func TestClaimEmitsOneEventAndFeed_NDC316(t *testing.T) {
	f := newFx(t)
	f.svc.Creator = &sqlRegistrar{f: f, refs: map[string]uuid.UUID{}}
	ctx, _, _ := f.svcAccount()
	a, _, err := f.svc.ConnectorCreate(ctx, ConnectorCreateInput{Name: "HTX Nhận quyền", CommuneCode: "30001", MST: "1600555666", IdemKey: "c1"})
	if err != nil {
		t.Fatal(err)
	}
	events := func() []map[string]any {
		t.Helper()
		rows, err := f.admin.Query(context.Background(), `SELECT payload FROM shared.outbox WHERE tenant_id = $1 AND event_type = $2 ORDER BY id`,
			f.tid, partyport.EventHTXAnchorClaimed)
		if err != nil {
			t.Fatal(err)
		}
		raws, err := pgx.CollectRows(rows, pgx.RowTo[[]byte])
		if err != nil {
			t.Fatal(err)
		}
		out := make([]map[string]any, len(raws))
		for i, r := range raws {
			if err := json.Unmarshal(r, &out[i]); err != nil {
				t.Fatal(err)
			}
		}
		return out
	}
	acc := ids.New()
	in := ClaimInput{AccountRef: acc, VerifiedMST: "1600555666", VerificationRef: "CV-316/TCT", IdemKey: "k1"}
	dry := in
	dry.DryRun = true
	if _, err := f.svc.Claim(f.kn(), a.AnchorID, dry); err != nil || len(events()) != 0 {
		t.Fatalf("chạy thử không phát sự kiện: %v %d", err, len(events()))
	}
	rep, err := f.svc.Claim(f.kn(), a.AnchorID, in)
	if err != nil || rep.EventID == nil {
		t.Fatalf("nhận quyền: %v", err)
	}
	// Gọi lại cùng khóa, khóa khác cùng tài khoản/Nút → lũy đẳng, không phát thêm.
	if _, err := f.svc.Claim(f.kn(), a.AnchorID, in); err != nil {
		t.Fatal(err)
	}
	in.IdemKey = "k2"
	if r, err := f.svc.Claim(f.kn(), a.AnchorID, in); err != nil || !r.Replayed {
		t.Fatalf("gọi lại khóa khác: %v", err)
	}
	evs := events()
	if len(evs) != 1 {
		t.Fatalf("nhận quyền phải phát đúng một sự kiện, có %d", len(evs))
	}
	e := evs[0]
	if e["anchor_id"] != a.AnchorID.String() || e["mst"] != "1600555666" || e["created_by"] != "kn" || e["org_ref"] != a.OrgRef.String() ||
		e["provisional_org_ref"] != a.OrgRef.String() || e["ledger_event_id"] != rep.EventID.String() || e["claimed_at"] == "" {
		t.Fatalf("payload: %v", e)
	}
	if _, leak := e["htx_account_ref"]; leak {
		t.Fatalf("payload không chứa tài khoản HTX: %v", e)
	}

	// Feed htx_anchor_claims: một bản ghi mỗi neo đã nhận quyền, khớp hợp đồng tích hợp; neo tạm không ra feed.
	if _, _, err := f.svc.ConnectorCreate(ctx, ConnectorCreateInput{Name: "HTX Chưa nhận", CommuneCode: "30001", MST: "1600777888", IdemKey: "c2"}); err != nil {
		t.Fatal(err)
	}
	c, err := integration.Get(FeedHTXAnchorClaims, 1)
	if err != nil {
		t.Fatal(err)
	}
	feed := ClaimFeed{Svc: f.svc}
	recs, err := feed.PublishedRecords(context.Background(), FeedHTXAnchorClaims, f.tid, "89")
	if err != nil || len(recs) != 1 {
		t.Fatalf("bản ghi feed: %d %v", len(recs), err)
	}
	if err := c.ValidateRecord(recs[0]); err != nil {
		t.Fatalf("bản ghi lệch hợp đồng: %v %s", err, recs[0])
	}
	var rec map[string]any
	if err := json.Unmarshal(recs[0], &rec); err != nil || rec["anchor_id"] != a.AnchorID.String() || rec["province_code"] != "89" || rec["created_by"] != "kn" {
		t.Fatalf("bản ghi: %v %v", rec, err)
	}
	if other, err := feed.PublishedRecords(context.Background(), FeedHTXAnchorClaims, ids.New(), "89"); err != nil || len(other) != 0 {
		t.Fatalf("tenant khác không thấy neo: %d %v", len(other), err)
	}
	for _, bad := range []struct {
		dataset string
		code    string
	}{{"price_board_daily", "89"}, {FeedHTXAnchorClaims, "AG"}} {
		if _, err := feed.PublishedRecords(context.Background(), bad.dataset, f.tid, bad.code); problem.From(err) == nil || problem.From(err).Code != ErrUnknownFeed.Code {
			t.Fatalf("tập/mã lạ %v: %v", bad, err)
		}
	}
}

// App HTX nhận quyền qua bề mặt tài khoản dịch vụ: tra MST, nhận quyền (lũy đẳng), phát đúng một sự kiện, ghi vết; neo
// đã nhận quyền bởi tài khoản khác → 409 và vẫn ghi vết.
func TestConnectorClaimByHTX_NDC316(t *testing.T) {
	f := newFx(t)
	f.svc.Creator = &sqlRegistrar{f: f, refs: map[string]uuid.UUID{}}
	kctx, _, _ := f.svcAccount()
	a, _, err := f.svc.ConnectorCreate(kctx, ConnectorCreateInput{Name: "HTX Tự nhận quyền", CommuneCode: "30001", MST: "1600888999", IdemKey: "h1"})
	if err != nil {
		t.Fatal(err)
	}
	hctx, actor := f.htxAccount()
	got, err := f.svc.ConnectorLookup(hctx, "1600-888-999")
	if err != nil || got.AnchorID != a.AnchorID {
		t.Fatalf("HTX tra MST: %+v %v", got, err)
	}
	acc := ids.New()
	in := ClaimInput{AccountRef: acc, VerifiedMST: "1600888999", VerificationRef: "TRA-CUU-TCT-01", IdemKey: "h2", DryRun: true}
	rep, err := f.svc.ConnectorClaim(hctx, a.AnchorID, in)
	if err != nil || rep.DryRun || rep.EventID == nil || rep.To.Party != "htx" || *rep.To.AccountRef != acc {
		t.Fatalf("HTX nhận quyền (bề mặt dịch vụ không chạy thử): %+v %v", rep, err)
	}
	again, err := f.svc.ConnectorClaim(hctx, a.AnchorID, in)
	if err != nil || !again.Replayed || *again.EventID != *rep.EventID {
		t.Fatalf("gọi lại: %+v %v", again, err)
	}
	other := in
	other.AccountRef, other.IdemKey = ids.New(), "h3"
	wantCode(t, func() error { _, err := f.svc.ConnectorClaim(hctx, a.AnchorID, other); return err }(), ErrAlreadyClaimed.Code, "tài khoản khác")
	if n := f.count(`SELECT count(*) FROM shared.outbox WHERE tenant_id = $1 AND event_type = $2`, f.tid, partyport.EventHTXAnchorClaimed); n != 1 {
		t.Fatalf("đúng một sự kiện nhận quyền, có %d", n)
	}
	var claims []auditRow
	for _, r := range f.audit() {
		if r.Actor == actor {
			claims = append(claims, r)
		}
	}
	want := []struct{ op, outcome string }{{"lookup", "found"}, {"claim", "claimed"}, {"claim", "replayed"}, {"claim", ErrAlreadyClaimed.Code}}
	if len(claims) != len(want) {
		t.Fatalf("vết kiểm toán HTX: %+v", claims)
	}
	for i, w := range want {
		if claims[i].Operation != w.op || claims[i].Outcome != w.outcome || (w.op == "claim" && (claims[i].AnchorID == nil || *claims[i].AnchorID != a.AnchorID)) {
			t.Fatalf("dòng %d: %+v muốn %v", i, claims[i], w)
		}
	}
}

// NDC-MKG-ANCHOR-CLIENT (#329, D-16): tài khoản dịch vụ MKG lập HTX tạm qua bề mặt bộ nối của lõi — created_by_kind = mkg
// suy từ vai (không từ thân yêu cầu), Nút HTX đứng độc lập; gọi lại cùng khóa → cùng neo; trùng MST (kể cả neo do KN lập)
// → 409 kèm existing_anchor_id; tra MST; token mang cả vai KN lẫn MKG → 403; mọi lời gọi một dòng vết kiểm toán; vai MKG
// không nhận quyền, không gọi Admin API.
func TestConnectorCreateByMKG_NDC329(t *testing.T) {
	f := newFx(t)
	reg := &sqlRegistrar{f: f, refs: map[string]uuid.UUID{}}
	f.svc.Creator = reg
	ctx, actor := f.mkgAccount()

	key := "mkg-" + ids.New().String()
	in := ConnectorCreateInput{Name: "HTX MKG lập", CommuneCode: "30001", MST: "1700 329-329", IdemKey: key}
	a, replayed, err := f.svc.ConnectorCreate(ctx, in)
	if err != nil || replayed || a.CreatedByKind != domain.CreatedByMKG || a.MST == nil || *a.MST != "1700329329" ||
		a.Status != domain.StatusProvisional || a.CreatedBy != actor || a.Confirmation != domain.ConfirmationUnconfirmed {
		t.Fatalf("MKG lập neo tạm: %+v %v", a, err)
	}
	if len(reg.got) != 1 || reg.got[0].ParentRef != uuid.Nil || reg.got[0].TaxCode != "1700329329" || reg.got[0].Representative != nil {
		t.Fatalf("Nút HTX của MKG phải đứng độc lập, không người đại diện: %+v", reg.got)
	}
	var by string
	if err := f.admin.QueryRow(context.Background(), `SELECT created_by_kind FROM pf_party.htx_anchor_event WHERE tenant_id = $1 AND anchor_id = $2`,
		f.tid, a.AnchorID).Scan(&by); err != nil || by != "mkg" {
		t.Fatalf("dòng sổ created_by_kind: %q %v", by, err)
	}
	again, replayed, err := f.svc.ConnectorCreate(ctx, in)
	if err != nil || !replayed || again.AnchorID != a.AnchorID || len(reg.refs) != 1 {
		t.Fatalf("gọi lại cùng khóa: %+v %v", again, err)
	}
	// Trùng MST với neo của chính MKG và với neo do App KN lập → 409 kèm existing_anchor_id, không tạo Nút.
	dup := in
	dup.IdemKey = "mkg-" + ids.New().String()
	_, _, err = f.svc.ConnectorCreate(ctx, dup)
	if p := problem.From(err); p == nil || p.Status != 409 || p.Code != ErrMSTTaken.Code || p.Extra["existing_anchor_id"] != a.AnchorID.String() {
		t.Fatalf("trùng MST: %v", err)
	}
	kctx, _, _ := f.svcAccount()
	kn, _, err := f.svc.ConnectorCreate(kctx, ConnectorCreateInput{Name: "HTX KN lập", CommuneCode: "30001", MST: "1700329330", IdemKey: "kn-329"})
	if err != nil || kn.CreatedByKind != domain.CreatedByExtension {
		t.Fatalf("KN lập neo tạm: %+v %v", kn, err)
	}
	_, _, err = f.svc.ConnectorCreate(ctx, ConnectorCreateInput{Name: "HTX MKG trùng KN", CommuneCode: "30001", MST: "1700-329-330", IdemKey: "mkg-dup-kn"})
	if p := problem.From(err); p == nil || p.Status != 409 || p.Extra["existing_anchor_id"] != kn.AnchorID.String() || p.Extra["existing_created_by"] != "kn" {
		t.Fatalf("MKG trùng MST của neo KN: %v", err)
	}
	if len(reg.refs) != 2 {
		t.Fatalf("409 không được tạo Nút: %d Nút", len(reg.refs))
	}
	got, err := f.svc.ConnectorLookup(ctx, "1700-329-329")
	if err != nil || got.AnchorID != a.AnchorID || got.CreatedByKind != "mkg" {
		t.Fatalf("MKG tra MST: %+v %v", got, err)
	}

	// Token mang cả hai vai → 403 (ghi vết); vai MKG không nhận quyền, không gọi Admin API.
	both, bothActor := f.mkgAccount(partyport.RoleAnchorSync)
	_, _, err = f.svc.ConnectorCreate(both, ConnectorCreateInput{Name: "HTX Hai vai", CommuneCode: "30001", IdemKey: "both"})
	wantCode(t, err, problem.Forbidden.Code, "token hai vai")
	if _, err := f.svc.ConnectorClaim(ctx, a.AnchorID, ClaimInput{AccountRef: ids.New(), VerifiedMST: "1700329329", VerificationRef: "CV-329", IdemKey: "c"}); !errors.Is(err, problem.Forbidden) {
		t.Fatalf("MKG nhận quyền: %v", err)
	}
	if _, _, err := f.svc.Create(ctx, CreateInput{CreatedBy: domain.CreatedByMKG, ManualReason: manualReason, IdemKey: "adm",
		NewCooperative: &partyport.CooperativeRegistration{Name: "HTX", CommuneCode: "30001"}}); !errors.Is(err, problem.Forbidden) {
		t.Fatalf("MKG gọi Admin API: %v", err)
	}

	var mine []auditRow
	var bothRows []auditRow
	for _, r := range f.audit() {
		switch r.Actor {
		case actor:
			mine = append(mine, r)
		case bothActor:
			bothRows = append(bothRows, r)
		}
	}
	want := []struct{ op, outcome string }{{"create", "created"}, {"create", "replayed"}, {"create", ErrMSTTaken.Code},
		{"create", ErrMSTTaken.Code}, {"lookup", "found"}}
	if len(mine) != len(want) {
		t.Fatalf("vết kiểm toán MKG: %+v", mine)
	}
	for i, w := range want {
		if mine[i].Operation != w.op || mine[i].Outcome != w.outcome {
			t.Fatalf("dòng %d: %+v muốn %v", i, mine[i], w)
		}
	}
	if len(bothRows) != 1 || bothRows[0].Outcome != problem.Forbidden.Code {
		t.Fatalf("vết kiểm toán token hai vai: %+v", bothRows)
	}
}

// D-38 (#329): trên Admin API, lập HTX tạm "do MKG" chỉ còn là thao tác tay có nhật ký — thiếu lý do hoặc lý do quá
// ngắn/dài → 422; có lý do → ghi vào details của dòng sổ provisional_created cùng actor_ref. Lập "do KN" không cần lý do.
func TestAdminCreateByMKGNeedsManualReason_NDC329(t *testing.T) {
	f := newFx(t)
	org := f.coop("")
	for _, r := range []string{"", "   ", "quá ngắn", string(make([]rune, 501))} {
		_, _, err := f.svc.Create(f.mkg(), CreateInput{OrgRef: org, CreatedBy: domain.CreatedByMKG, ManualReason: r, IdemKey: "m-" + ids.New().String()})
		if p := problem.From(err); p == nil || p.Code != problem.Validation.Code || len(p.Errors) != 1 || p.Errors[0].Field != "manual_reason" {
			t.Fatalf("lý do %q: %v", r, err)
		}
	}
	if n := f.count(`SELECT count(*) FROM pf_party.htx_anchor WHERE tenant_id = $1`, f.tid); n != 0 {
		t.Fatalf("thiếu lý do không được ghi sổ: %d neo", n)
	}
	ctx := f.mkg()
	a, _, err := f.svc.Create(ctx, CreateInput{OrgRef: org, CreatedBy: domain.CreatedByMKG, ManualReason: "  " + manualReason + " ", IdemKey: "m-ok"})
	if err != nil || a.CreatedByKind != domain.CreatedByMKG {
		t.Fatalf("lập tay có lý do: %+v %v", a, err)
	}
	_, evs, err := f.svc.Get(ctx, a.AnchorID)
	if err != nil || len(evs) != 1 || evs[0].Action != "provisional_created" {
		t.Fatalf("sổ: %+v %v", evs, err)
	}
	var d map[string]string
	if err := json.Unmarshal(evs[0].Details, &d); err != nil || d["manual_reason"] != manualReason {
		t.Fatalf("nhật ký thao tác tay: %s %v", evs[0].Details, err)
	}
	kn, _, err := f.svc.Create(f.kn(), CreateInput{OrgRef: f.coop(""), CreatedBy: domain.CreatedByExtension, IdemKey: "k-ok"})
	if err != nil {
		t.Fatalf("KN lập không cần lý do: %v", err)
	}
	if _, evs, _ := f.svc.Get(ctx, kn.AnchorID); len(evs) != 1 || len(evs[0].Details) != 0 {
		t.Fatalf("dòng sổ KN không có details: %+v", evs)
	}
}
