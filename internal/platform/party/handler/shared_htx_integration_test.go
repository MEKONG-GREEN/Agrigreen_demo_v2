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

// fakeSharedHTX là hệ HTX giả (port.SharedHTXData): dữ liệu cố định theo Nút, ghi lại tenant của context và nhóm lõi
// xin ở mỗi lần đọc. Đường SQL thật trên view pf_cooperative_pub: cooperative/member/app/sharedhtx_integration_test.go.
type fakeSharedHTX struct {
	mu    sync.Mutex
	data  map[uuid.UUID]port.SharedHTX
	calls []sharedHTXCall
}

type sharedHTXCall struct {
	tenant, coop uuid.UUID
	groups       []string
}

func newFakeSharedHTX() *fakeSharedHTX { return &fakeSharedHTX{data: map[uuid.UUID]port.SharedHTX{}} }

func (f *fakeSharedHTX) SharedHTX(ctx context.Context, coop uuid.UUID, groups []string) (port.SharedHTX, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return port.SharedHTX{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, sharedHTXCall{tenant: tid, coop: coop, groups: slices.Clone(groups)})
	d := f.data[coop]
	out := port.SharedHTX{Confirmation: d.Confirmation}
	if slices.Contains(groups, port.FieldGroupProfile) {
		out.Profile = d.Profile
	}
	if slices.Contains(groups, port.FieldGroupProduction) {
		out.Production = d.Production
	}
	if slices.Contains(groups, port.FieldGroupPlots) {
		out.Plots = d.Plots
	}
	return out, nil
}

// last trả lần đọc cuối của Nút coop.
func (f *fakeSharedHTX) last(coop uuid.UUID) (sharedHTXCall, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.calls) - 1; i >= 0; i-- {
		if f.calls[i].coop == coop {
			return f.calls[i], true
		}
	}
	return sharedHTXCall{}, false
}

// seedHTXData đặt dữ liệu hệ HTX giả cho tenant bên cấp: hồ sơ, xã viên, thửa, vụ mở, neo đã nhận quyền của coop1; một
// thửa của coop2 (giá trị như hệ HTX đọc từ view — xem bài kiểm của pf/cooperative).
func (f *fixture) seedHTXData(coop1, coop2 uuid.UUID, claimed time.Time) {
	dec := decimal.RequireFromString
	opt := func(s string) *decimal.Decimal { d := dec(s); return &d }
	office, est := "Ấp 1, xã A", time.Date(2019, 3, 1, 0, 0, 0, 0, time.UTC)
	f.htx.data[coop1] = port.SharedHTX{
		Confirmation: port.SharedConfirmation{Confirmed: true, ClaimedAt: &claimed},
		Profile: &port.SharedProfile{HeadOffice: &office, EstablishedOn: &est, AreaHa: opt("120.5"), Lat: opt("10.3861"), Lon: opt("105.4352"),
			MemberHouseholds: 2, UpdatedAt: time.Now().UTC()},
		Production: &port.SharedProduction{PlotCount: 1, PlotAreaHa: dec("2.5"), Seasons: []port.SharedSeason{{SeasonCode: "DX", SeasonYear: 2026,
			VarietyCode: "OM5451", Seasons: 1, AreaHa: dec("2.5"), FirstSowingDate: time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC),
			LastExpectedHarvestOn: time.Date(2027, 2, 20, 0, 0, 0, 0, time.UTC), ExpectedKg: opt("4200.5"), SOPSteps: 20, SOPDone: 7}}},
		Plots: []port.SharedPlot{{Ref: ids.New(), CommuneCode: "30001", Status: "active", AreaHa: dec("2.5")}},
	}
	f.htx.data[coop2] = port.SharedHTX{Plots: []port.SharedPlot{{Ref: ids.New(), CommuneCode: "30001", Status: "active", AreaHa: dec("3.0")}}}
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
	claimed := time.Date(2026, 11, 20, 3, 0, 0, 0, time.UTC)
	f.seedHTXData(coop1, coop2, claimed)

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
	// MST, mã neo: null tới khi sổ định danh ở lõi (#316) gộp.
	if id["mst"] != nil || id["anchor_id"] != nil || id["commune_code"] != "30001" || id["confirmation_status"] != "confirmed" ||
		id["claimed_at"] != claimed.Format(time.RFC3339Nano) {
		t.Fatalf("nhóm 0 của HTX 1: %v", id)
	}
	if gs := groupsOf(a); !slices.Equal(gs, []string{"profile", "production"}) {
		t.Fatalf("nhóm hiệu lực HTX 1: %v", gs)
	}
	prof, _ := a["profile"].(map[string]any)
	if prof == nil || prof["area_ha"] != "120.5" || prof["established_on"] != "2019-03-01" || prof["member_households"] != float64(2) ||
		prof["lat"] != "10.3861" || prof["lon"] != "105.4352" || prof["head_office"] != "Ấp 1, xã A" {
		t.Fatalf("nhóm 1 của HTX 1: %v", a["profile"])
	}
	prod, _ := a["production"].(map[string]any)
	seasons, _ := prod["open_seasons"].([]any)
	if prod == nil || prod["plot_count"] != float64(1) || prod["plot_area_ha"] != "2.5" || len(seasons) != 1 {
		t.Fatalf("nhóm 2 của HTX 1 (thửa retired không tính): %v", a["production"])
	}
	if s0 := seasons[0].(map[string]any); s0["season_code"] != "DX" || s0["variety_code"] != "OM5451" || s0["area_ha"] != "2.5" ||
		s0["expected_kg"] != "4200.5" || s0["actual_kg"] != nil || s0["sop_steps"] != float64(20) || s0["sop_steps_done"] != float64(7) ||
		s0["first_sowing_date"] != "2026-11-02" || s0["last_expected_harvest_date"] != "2027-02-20" {
		t.Fatalf("vụ mở HTX 1: %v", s0)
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
	if ps, _ := b["plots"].([]any); len(ps) != 1 || ps[0].(map[string]any)["area_ha"] != "3" {
		t.Fatalf("nhóm 3 thửa: %v", b["plots"])
	}
	if id2 := b["identity"].(map[string]any); id2["claimed_at"] != nil || id2["confirmation_status"] != "unconfirmed" || id2["commune_code"] != "30002" {
		t.Fatalf("nhóm 0 của HTX chưa có neo: %v", id2)
	}
	// Lõi xin hệ HTX ở tenant bên cấp (bằng chứng H4), đúng nhóm của cấp quyền (không gồm Nút chưa duyệt).
	for coop, want := range map[uuid.UUID][]string{coop1: {"profile", "production"}, coop2: {"representative", "plots"}} {
		if c, ok := f.htx.last(coop); !ok || c.tenant != f.tenant || !slices.Equal(c.groups, want) {
			t.Fatalf("lời gọi hệ HTX cho %s: %+v (có %v), muốn tenant bên cấp, nhóm %v", coop, c, ok, want)
		}
	}
	if _, ok := f.htx.last(coop3); ok {
		t.Fatal("lõi xin dữ liệu HTX của cấp quyền chưa duyệt")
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
	if id := a["identity"].(map[string]any); id["confirmation_status"] != "confirmed" || id["commune_code"] != "30001" || id["claimed_at"] == nil {
		t.Fatalf("sau thu hồi mất nhóm 0: %v", id)
	}
	if c, _ := f.htx.last(coop1); len(c.groups) != 0 {
		t.Fatalf("sau thu hồi lõi vẫn xin nhóm 1–3: %v", c.groups)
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
