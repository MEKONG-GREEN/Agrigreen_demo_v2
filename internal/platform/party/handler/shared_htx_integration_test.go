package handler_test

import (
	"context"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/port"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/authz"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/ids"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/tenant"
)

// fakeSharedHTX là partyport.SharedHTX trong bộ nhớ: chỉ trả dữ liệu khi ngữ cảnh ở tenant bên cấp (mô phỏng RLS
// của pf_coop) và đếm lời gọi từng hàm — chứng minh nhóm không được cấp thì không đọc. Phần SQL thật của
// pf/cooperative kiểm ở cooperative/member/store (TestSharedHTXStore_NDC317).
type fakeSharedHTX struct {
	mu      sync.Mutex
	owner   uuid.UUID
	anchors map[uuid.UUID]port.HTXIdentity
	calls   map[string]int
}

func (f *fakeSharedHTX) inOwner(ctx context.Context, fn string) (bool, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return false, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls[fn]++
	return tid == f.owner, nil
}

func (f *fakeSharedHTX) count(fn string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[fn]
}

func (f *fakeSharedHTX) Identity(ctx context.Context, coop uuid.UUID) (port.HTXIdentity, error) {
	ok, err := f.inOwner(ctx, "identity")
	if err != nil || !ok {
		return port.HTXIdentity{}, err
	}
	return f.anchors[coop], nil
}

func (f *fakeSharedHTX) Production(ctx context.Context, coop uuid.UUID) (port.HTXProduction, error) {
	ok, err := f.inOwner(ctx, "production")
	if err != nil || !ok {
		return port.HTXProduction{Seasons: []port.HTXSeasonTotal{}}, err
	}
	exp := decimal.RequireFromString("42000.5")
	return port.HTXProduction{PlotCount: 3, PlotAreaHa: decimal.RequireFromString("7.25"), Seasons: []port.HTXSeasonTotal{{
		SeasonCode: "DX", SeasonYear: 2026, VarietyCode: "OM5451", Seasons: 2, AreaHa: decimal.RequireFromString("4.5"),
		FirstSowingDate: time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC), LastExpectedHarvestOn: time.Date(2027, 2, 20, 0, 0, 0, 0, time.UTC),
		ExpectedKg: &exp, SOPSteps: 20, SOPDone: 7}}}, nil
}

func (f *fakeSharedHTX) Plots(ctx context.Context, coop uuid.UUID) ([]port.HTXPlot, error) {
	ok, err := f.inOwner(ctx, "plots")
	if err != nil || !ok {
		return []port.HTXPlot{}, err
	}
	return []port.HTXPlot{{Ref: coop, CommuneCode: "30001", Status: "active", AreaHa: decimal.RequireFromString("2.5")}}, nil
}

func htxProposal(grantee, coop uuid.UUID, groups ...string) map[string]any {
	m := proposal(grantee, port.KindHTXProfile)
	m["purpose_code"], m["basis_ref"], m["field_subject_ref"], m["field_groups"] = "khuyen-nong", "TT-HTX-2026-001", coop.String(), groups
	return m
}

// grantHTX đề xuất + duyệt (hai quản trị khác nhau, R-56) một cấp quyền htx_profile; trả mã cấp quyền.
func (f *fixture) grantHTX(grantee, coop uuid.UUID, groups ...string) string {
	f.t.Helper()
	a, b := f.as(f.tenant, uuid.Nil, authz.RolePlatformAdmin), f.as(f.tenant, uuid.Nil, authz.RolePlatformAdmin)
	r := a.adminDo(http.MethodPost, "/v1/share-grants", htxProposal(grantee, coop, groups...))
	wantStatus(f.t, r, http.StatusCreated, "đề xuất htx_profile")
	if str(r.body, "field_subject_ref") != coop.String() {
		f.t.Fatalf("field_subject_ref: %v", r.body)
	}
	id := str(r.body, "id")
	wantStatus(f.t, b.adminDo(http.MethodPost, "/v1/share-grants/"+id+"/approve", nil), http.StatusCreated, "duyệt htx_profile")
	return id
}

func byGrant(r resp, id string) map[string]any {
	for _, it := range items(r) {
		if it["grant_id"] == id {
			return it
		}
	}
	return nil
}

func groupsOf(it map[string]any) []string {
	raw, _ := it["field_groups"].([]any)
	out := []string{}
	for _, g := range raw {
		out = append(out, g.(string))
	}
	return out
}

// NDC-SHARE-FIELD-SCOPE (#317; ADR-0061 mục 2 bước 4–6, phụ lục A): hợp đồng đọc hồ sơ HTX theo nhóm trường —
// nhóm 0 luôn có, nhóm 1–3 chỉ khi cấp quyền đang hiệu lực và có nhóm đó, thu hồi → chỉ còn nhóm 0, tenant khác
// không thấy gì; mỗi cấp quyền đọc được ghi một dòng sổ đọc ở tenant bên cấp.
func TestSharedHTXProfiles_NDC317(t *testing.T) {
	f := newFixture(t)
	root := f.root()
	tr := f.seedTree(root)
	coop1 := tr.c1
	coop2 := root.createOrg(map[string]any{"kind": "cooperative", "name": "HTX Đại Diện", "admin_unit_code": "30002", "parent_ref": tr.t30002.String(),
		"representative": map[string]any{"full_name": "Nguyễn Văn An", "phone": "0901234567"},
		"cooperative":    map[string]any{"area_ha": "50"}})
	coop3 := root.createOrg(map[string]any{"kind": "cooperative", "name": "HTX Chưa Duyệt", "admin_unit_code": "30001", "parent_ref": tr.t30001.String()})
	f.profiles.setHouseholds(coop1, 17)
	anchor, mst, claimed := ids.New(), "0312345678", time.Date(2026, 11, 20, 3, 0, 0, 0, time.UTC)
	htx := &fakeSharedHTX{owner: f.tenant, calls: map[string]int{},
		anchors: map[uuid.UUID]port.HTXIdentity{coop1: {AnchorID: &anchor, MST: &mst, Confirmed: true, ClaimedAt: &claimed}}}
	f.mod.UseSharedHTX(htx)

	kn := ids.New() // tenant bên nhận (App KN)
	admin := f.as(f.tenant, uuid.Nil, authz.RolePlatformAdmin)

	// --- Đề xuất sai → 422 (không ghi gì).
	bad := map[string]map[string]any{
		"htx_profile thiếu Nút": func() map[string]any {
			m := htxProposal(kn, coop1, "profile")
			delete(m, "field_subject_ref")
			return m
		}(),
		"htx_profile thiếu nhóm":   htxProposal(kn, coop1),
		"nhóm lạ":                  htxProposal(kn, coop1, "finance"),
		"htx_profile thiếu căn cứ": func() map[string]any { m := htxProposal(kn, coop1, "profile"); delete(m, "basis_ref"); return m }(),
		"htx_profile kèm loại khác": func() map[string]any {
			m := htxProposal(kn, coop1, "profile")
			m["kinds"] = []string{"htx_profile", "plot_directory"}
			return m
		}(),
		"phạm vi trường với loại khác": func() map[string]any {
			m := proposal(kn, port.KindPlotDirectory)
			m["field_groups"] = []string{"profile"}
			return m
		}(),
		"Nút không phải HTX":            htxProposal(kn, tr.p89, "profile"),
		"Nút không có ở tenant bên cấp": htxProposal(kn, ids.New(), "profile"),
	}
	before := f.countIn(f.tenant, "pf_party.share_grant")
	for name, body := range bad {
		if r := admin.adminDo(http.MethodPost, "/v1/share-grants", body); r.status != http.StatusUnprocessableEntity {
			t.Errorf("%s: muốn 422, nhận %d %v", name, r.status, r.body)
		}
	}
	if n := f.countIn(f.tenant, "pf_party.share_grant"); n != before {
		t.Fatalf("đề xuất sai đã ghi bảng chiếu: %d → %d", before, n)
	}

	g1 := f.grantHTX(kn, coop1, "production", "profile") // nhóm 1 + 2
	g2 := f.grantHTX(kn, coop2, "plots", "representative")
	// Đề xuất chưa duyệt: bên nhận không thấy.
	pending := admin.adminDo(http.MethodPost, "/v1/share-grants", htxProposal(kn, coop3, "profile"))
	wantStatus(t, pending, http.StatusCreated, "đề xuất chưa duyệt")
	if gs := groupsOf(pending.body); !slices.Equal(gs, []string{"profile"}) {
		t.Fatalf("field_groups của cấp quyền: %v", gs)
	}

	reader := f.as(kn, uuid.Nil, port.RolePartnerSync)
	r := reader.appDo(http.MethodGet, "/v1/shared/htx-profiles", nil)
	wantStatus(t, r, http.StatusOK, "bên nhận đọc")
	if n := len(items(r)); n != 2 {
		t.Fatalf("bên nhận thấy %d cấp quyền, muốn 2 (đề xuất chưa duyệt không có): %v", n, r.body)
	}
	a := byGrant(r, g1)
	if a == nil || a["grant_status"] != "active" || a["cooperative_ref"] != coop1.String() {
		t.Fatalf("cấp quyền 1: %v", a)
	}
	id := a["identity"].(map[string]any)
	if id["mst"] != mst || id["anchor_id"] != anchor.String() || id["commune_code"] != "30001" || id["confirmation_status"] != "confirmed" ||
		id["claimed_at"] == nil {
		t.Fatalf("nhóm 0 của HTX 1: %v", id)
	}
	if gs := groupsOf(a); !slices.Equal(gs, []string{"profile", "production"}) {
		t.Fatalf("nhóm hiệu lực HTX 1: %v", gs)
	}
	prof, _ := a["profile"].(map[string]any)
	if prof == nil || prof["area_ha"] != "120.5" || prof["established_on"] != "2019-03-01" || prof["member_households"] != float64(17) || prof["lat"] == nil {
		t.Fatalf("nhóm 1 của HTX 1: %v", a["profile"])
	}
	prod, _ := a["production"].(map[string]any)
	seasons, _ := prod["open_seasons"].([]any)
	if prod == nil || prod["plot_count"] != float64(3) || prod["plot_area_ha"] != "7.25" || len(seasons) != 1 {
		t.Fatalf("nhóm 2 của HTX 1: %v", a["production"])
	}
	for _, k := range []string{"household_ref", "plot_ref"} {
		if _, ok := seasons[0].(map[string]any)[k]; ok {
			t.Fatalf("nhóm 2 lộ %s: %v", k, seasons[0])
		}
	}
	if a["representative"] != nil || a["plots"] != nil {
		t.Fatalf("HTX 1 không cấp nhóm 3 nhưng có: đại diện %v, thửa %v", a["representative"], a["plots"])
	}

	b := byGrant(r, g2)
	if b == nil || b["profile"] != nil || b["production"] != nil {
		t.Fatalf("HTX 2 không cấp nhóm 1–2 nhưng có: %v", b)
	}
	rep, _ := b["representative"].(map[string]any)
	if rep == nil || rep["label"] != "Nguyễn A." || rep["masked_phone"] != "xxx 567" || rep["unavailable"] != false {
		t.Fatalf("nhóm 3 người đại diện (kho định danh): %v", b["representative"])
	}
	if ps, _ := b["plots"].([]any); len(ps) != 1 {
		t.Fatalf("nhóm 3 thửa: %v", b["plots"])
	}
	if id2 := b["identity"].(map[string]any); id2["anchor_id"] != nil || id2["confirmation_status"] != "unconfirmed" || id2["commune_code"] != "30002" {
		t.Fatalf("nhóm 0 của HTX chưa có neo: %v", id2)
	}
	// Nhóm không cấp thì không đọc: HTX 1 đọc production (không plots), HTX 2 đọc plots (không production).
	if htx.count("production") != 1 || htx.count("plots") != 1 || htx.count("identity") != 2 {
		t.Fatalf("lời gọi pf/cooperative: %v", htx.calls)
	}
	// Mỗi cấp quyền đọc được: một dòng sổ đọc ở tenant bên cấp.
	if n := f.countIn(f.tenant, "pf_party.partner_read_log WHERE kind = 'htx_profile' AND grantee_tenant_id = '"+kn.String()+"'"); n != 2 {
		t.Fatalf("sổ đọc htx_profile: %d dòng, muốn 2", n)
	}

	// --- Phân trang theo grant_id.
	p1 := reader.appDo(http.MethodGet, "/v1/shared/htx-profiles?limit=1", nil)
	next := str(p1.body, "next_cursor")
	if len(items(p1)) != 1 || next == "" {
		t.Fatalf("trang 1: %v", p1.body)
	}
	p2 := reader.appDo(http.MethodGet, "/v1/shared/htx-profiles?limit=1&cursor="+next, nil)
	if len(items(p2)) != 1 || p2.body["next_cursor"] != nil || items(p2)[0]["grant_id"] == items(p1)[0]["grant_id"] {
		t.Fatalf("trang 2: %v", p2.body)
	}

	// --- Thu hồi → lần đọc kế tiếp chỉ còn nhóm 0.
	wantStatus(t, admin.adminDo(http.MethodPost, "/v1/share-grants/"+g1+"/revoke", map[string]any{"reason": "HTX thu hồi thỏa thuận chia sẻ (thử)"}),
		http.StatusCreated, "thu hồi")
	r = reader.appDo(http.MethodGet, "/v1/shared/htx-profiles", nil)
	a = byGrant(r, g1)
	if a == nil || a["grant_status"] != "revoked" || len(groupsOf(a)) != 0 || a["profile"] != nil || a["production"] != nil ||
		a["representative"] != nil || a["plots"] != nil {
		t.Fatalf("sau thu hồi còn nhóm 1–3: %v", a)
	}
	if id := a["identity"].(map[string]any); id["mst"] != mst || id["anchor_id"] != anchor.String() || id["confirmation_status"] != "confirmed" {
		t.Fatalf("sau thu hồi mất nhóm 0: %v", id)
	}
	if htx.count("production") != 2 { // trang 1 + lần đọc đầu; sau thu hồi không đọc thêm
		t.Fatalf("sau thu hồi vẫn đọc nhóm 2: %v", htx.calls)
	}
	if b := byGrant(r, g2); b == nil || b["grant_status"] != "active" || b["representative"] == nil {
		t.Fatalf("thu hồi cấp quyền 1 ảnh hưởng cấp quyền 2: %v", b)
	}

	// --- Tenant khác (kể cả cùng vai) không thấy; vai khác bị từ chối.
	other := f.as(ids.New(), uuid.Nil, port.RolePartnerSync)
	if r := other.appDo(http.MethodGet, "/v1/shared/htx-profiles", nil); r.status != http.StatusOK || len(items(r)) != 0 {
		t.Fatalf("tenant khác thấy hồ sơ HTX: %d %v", r.status, r.body)
	}
	if r := f.as(kn, uuid.Nil, authz.RolePlatformAdmin).appDo(http.MethodGet, "/v1/shared/htx-profiles", nil); r.status != http.StatusForbidden {
		t.Fatalf("vai không phải mkg_sync: muốn 403, nhận %d %v", r.status, r.body)
	}
	if r := f.as(f.tenant, uuid.Nil, port.RolePartnerSync).appDo(http.MethodGet, "/v1/shared/htx-profiles", nil); len(items(r)) != 0 {
		t.Fatalf("bên cấp đọc như bên nhận: %v", r.body)
	}

	// Sổ phụ điều khoản mang phạm vi trường, chuỗi băm còn nguyên.
	if n := f.countIn(f.tenant, "pf_party.share_grant_terms WHERE field_subject_ref = '"+coop2.String()+"' AND field_groups = ARRAY['representative','plots']"); n != 1 {
		t.Fatalf("share_grant_terms phạm vi trường HTX 2: %d", n)
	}
	f.verifyStream(f.tenant, "pf_party.share_grant_terms", "terms:"+g2, 1)
}
