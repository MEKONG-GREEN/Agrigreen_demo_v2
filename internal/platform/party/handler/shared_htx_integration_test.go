package handler_test

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/port"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/authz"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/ids"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/migrations"
)

// seedHTXData ghi dữ liệu nguồn của hệ HTX (bảng pf_coop, vai admin — như HTX tự nhập) cho tenant bên cấp: hồ sơ,
// xã viên, thửa, vụ mở, neo đã nhận quyền của coop1; một thửa của coop2. Lõi chỉ đọc qua view pf_cooperative_pub.
func (f *fixture) seedHTXData(coop1, coop2, anchor uuid.UUID, claimed time.Time) {
	f.t.Helper()
	admin := f.env.AdminPool(f.t, migrations.PF)
	tid, actor := f.tenant, ids.New()
	exec := func(q string, args ...any) {
		f.t.Helper()
		if _, err := admin.Exec(context.Background(), q, args...); err != nil {
			f.t.Fatalf("seed HTX: %v", err)
		}
	}
	exec(`INSERT INTO pf_coop.cooperative(tenant_id,org_ref,area_ha,established_on,location,head_office)
	  VALUES($1,$2,120.5,'2019-03-01',ST_SetSRID(ST_MakePoint(105.4352,10.3861),4326),'Ấp 1, xã A')
	  ON CONFLICT (tenant_id,org_ref) DO UPDATE SET area_ha=EXCLUDED.area_ha,established_on=EXCLUDED.established_on,
	    location=EXCLUDED.location,head_office=EXCLUDED.head_office`, tid, coop1)
	for i := 0; i < 2; i++ {
		hh := ids.New()
		exec(`INSERT INTO pf_coop.household(tenant_id,household_ref,commune_code,active,created_by) VALUES($1,$2,'30001',true,$3)`, tid, hh, actor)
		exec(`INSERT INTO pf_coop.household_membership(tenant_id,id,household_ref,org_ref,since_date) VALUES($1,$2,$3,$4,'2026-01-01')`, tid, ids.New(), hh, coop1)
	}
	plot := func(coop uuid.UUID, status, area string) uuid.UUID {
		ref := ids.New()
		exec(`INSERT INTO pf_coop.plot(tenant_id,ref,code,commune_code,cooperative_ref,status,current_version,current_boundary_id,
		  geom,area_ha,source,created_by) VALUES($1,$2,$3,'30001',$4,$5,1,$6,
		  ST_Multi(ST_GeomFromText('POLYGON((105 10,105.001 10,105.001 10.001,105 10.001,105 10))',4326)),$7,'web',$8)`,
			tid, ref, "P-"+ref.String()[24:], coop, status, ids.New(), area, actor)
		return ref
	}
	p1 := plot(coop1, "active", "2.5")
	plot(coop1, "retired", "1.0")
	plot(coop2, "active", "3.0")
	season := ids.New()
	exec(`INSERT INTO pf_coop.season_current(tenant_id,season_ref,plot_ref,plot_code,household_ref,cooperative_ref,commune_code,
	 season_code,season_year,variety_code,sop_template_ref,sop_version_id,sop_version_no,sowing_date,expected_harvest_date,
	 harvest_open_date,area_ha,status,current_event_id,version,location_status,gps_source,on_behalf,opened_by,opened_at)
	 VALUES($1,$2,$3,'P1',$4,$5,'30001','DX',2026,'OM5451',$6,$7,1,'2026-11-02','2027-02-20','2027-02-01',2.5,'open',$8,1,'matched','manual',false,$9,now())`,
		tid, season, p1, ids.New(), coop1, ids.New(), ids.New(), ids.New(), actor)
	exec(`INSERT INTO pf_coop.yield_summary(tenant_id,season_ref,plot_ref,household_ref,cooperative_ref,commune_code,
	 season_code,season_year,variety_code,status,area_ha,expected_kg,actual_kg,sop_steps,sop_mandatory_steps,
	 sop_steps_done,sop_mandatory_done,approved_logs,pending_logs)
	 VALUES($1,$2,$3,$4,$5,'30001','DX',2026,'OM5451','open',2.5,4200.500,NULL,20,0,7,0,0,0)`, tid, season, p1, ids.New(), coop1)
	exec(`INSERT INTO pf_coop.htx_anchor(tenant_id,anchor_id,anchor_key,mst,status,created_by_kind,created_by,
	 provisional_org_ref,org_ref,htx_account_ref,claimed_at,claimed_by,last_event_id,last_seq)
	 VALUES($1,$2,'0312345678','0312345678','claimed','kn',$3,$4,$4,$5,$6,$3,$7,2)`, tid, anchor, actor, coop1, ids.New(), claimed, ids.New())
	exec(`INSERT INTO pf_coop.htx_anchor_alias(tenant_id,org_ref,anchor_id,role,event_id) VALUES($1,$2,$3,'provisional',$4)`, tid, coop1, anchor, ids.New())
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
	anchor, claimed := ids.New(), time.Date(2026, 11, 20, 3, 0, 0, 0, time.UTC)
	f.seedHTXData(coop1, coop2, anchor, claimed)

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
