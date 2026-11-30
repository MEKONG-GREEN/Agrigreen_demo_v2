package e2e

import (
	"net/http"
	"testing"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/tests/e2e/harness"
	"github.com/google/uuid"
)

// NDC-MKG-ANCHOR-CLIENT (#329, D-16, D-38): HTTP thật qua assembly. Tài khoản dịch vụ MKG (vai mkg_anchor_sync, không
// MFA, phạm vi cả tenant — có hay không org_ref) lập HTX tạm ở sổ định danh của lõi — created_by = mkg, Nút HTX do party tạo đứng độc lập; trùng
// MST → 409 kèm existing_anchor_id; tra MST; mọi API khác → 403. Admin API lập "do MKG" chỉ còn là thao tác tay có lý do.
func TestConnectorMKGServiceAccount_NDC329(t *testing.T) {
	s := harness.New(t)
	tid := harness.NewTenant()
	root := s.User(harness.UserSpec{Tenant: tid, MFA: true, Roles: []string{"platform_admin", "masterdata_admin", "registry_admin", "vault_registrar"}})
	must := func(r harness.Resp, status int, what string) harness.Resp {
		t.Helper()
		if r.Status != status {
			t.Fatalf("%s: muốn %d, nhận %d %s", what, status, r.Status, trim(r.Raw))
		}
		return r
	}
	must(root.Do(harness.Admin, http.MethodPost, "/v1/masterdata/seed", "", map[string]any{}), 200, "seed")
	mkgNode := must(root.Do(harness.Admin, http.MethodPost, "/v1/orgs", "", map[string]any{"kind": "mkg", "code": "MKG", "name": "Mekong Green"}), 201, "Nút MKG")
	svc := s.User(harness.UserSpec{Tenant: tid, Roles: []string{"mkg_anchor_sync"}})

	body := map[string]any{"name": "HTX MKG Ninh Kiều", "admin_unit_code": communeNK, "mst": "1800-329-329"}
	key := harness.NewIdem()
	first := must(svc.Do(harness.App, http.MethodPost, "/v1/connector/htx-anchors", key, body), 201, "MKG lập neo tạm")
	if first.Str("created_by") != "mkg" || first.Str("mst") != "1800329329" || first.Str("status") != "provisional" || first.Str("confirmation_status") != "unconfirmed" {
		t.Fatalf("neo tạm: %s", trim(first.Raw))
	}
	again := svc.Do(harness.App, http.MethodPost, "/v1/connector/htx-anchors", key, body)
	if (again.Status != 200 && again.Status != 201) || again.Str("anchor_id") != first.Str("anchor_id") {
		t.Fatalf("gọi lại cùng khóa: %d %s", again.Status, trim(again.Raw))
	}
	dup := must(svc.Do(harness.App, http.MethodPost, "/v1/connector/htx-anchors", harness.NewIdem(), body), 409, "trùng MST")
	if dup.Code() != "cooperative.htx_anchor_mst_taken" || dup.Str("existing_anchor_id") != first.Str("anchor_id") {
		t.Fatalf("409 phải kèm existing_anchor_id: %s", trim(dup.Raw))
	}
	if found := must(svc.Do(harness.App, http.MethodGet, "/v1/connector/htx-anchors?mst=1800329329", "", nil), 200, "tra MST"); found.Str("anchor_id") != first.Str("anchor_id") {
		t.Fatalf("tra MST: %s", trim(found.Raw))
	}
	// Nút HTX do party tạo: hồ sơ có MST, không người đại diện, đứng độc lập (không dưới Nút MKG).
	profile := must(root.Do(harness.App, http.MethodGet, "/v1/cooperatives/"+first.Str("org_ref"), "", nil), 200, "hồ sơ HTX")
	if profile.Str("tax_code") != "1800329329" || profile.Str("representative_ref") != "" || profile.Str("parent_ref") != "" {
		t.Fatalf("hồ sơ: %s", trim(profile.Raw))
	}
	// Token mang org_ref = Nút MKG: lời gọi vẫn chạy không gắn Nút (RLS p_scope của hồ sơ HTX không thu hẹp về Nút MKG).
	withOrg := s.User(harness.UserSpec{Tenant: tid, Org: uuid.MustParse(str(obj(mkgNode.Body, "org"), "ref")), Roles: []string{"mkg_anchor_sync"}})
	if r := must(withOrg.Do(harness.App, http.MethodPost, "/v1/connector/htx-anchors", harness.NewIdem(), map[string]any{"name": "HTX MKG Long Xuyên",
		"admin_unit_code": communeLX}), 201, "MKG có org_ref"); r.Str("created_by") != "mkg" {
		t.Fatalf("MKG có org_ref: %s", trim(r.Raw))
	}
	// Scope hẹp: tài khoản dịch vụ MKG không nhận quyền, không gọi Admin API hay sổ tổ chức.
	for _, c := range []struct {
		sf     harness.Surface
		method string
		path   string
		body   any
	}{
		{harness.App, http.MethodPost, "/v1/connector/htx-anchors/" + first.Str("anchor_id") + "/claim", map[string]any{"account_ref": uuid.NewString(),
			"verified_mst": "1800329329", "verification_ref": "CV-329"}},
		{harness.App, http.MethodGet, "/v1/cooperatives", nil},
		{harness.Admin, http.MethodGet, "/v1/htx-anchors", nil},
		{harness.Admin, http.MethodPost, "/v1/htx-anchors", map[string]any{"created_by": "mkg", "manual_reason": "Thử lập qua Admin API", "org_ref": first.Str("org_ref")}},
		{harness.Admin, http.MethodPost, "/v1/orgs", map[string]any{"kind": "cooperative", "name": "HTX Y", "admin_unit_code": communeNK}},
	} {
		if r := svc.Do(c.sf, c.method, c.path, harness.NewIdem(), c.body); r.Status != http.StatusForbidden {
			t.Errorf("tài khoản dịch vụ MKG gọi %s %s: %d %s", c.method, c.path, r.Status, trim(r.Raw))
		}
	}

	// D-38: quản trị nền tảng lập "do MKG" thiếu lý do → 422; có lý do → 201 và lý do nằm trong sổ của neo.
	manual := map[string]any{"created_by": "mkg", "mst": "1800329330", "new_cooperative": map[string]any{"name": "HTX MKG lập tay", "admin_unit_code": communeNK}}
	if r := must(root.Do(harness.Admin, http.MethodPost, "/v1/htx-anchors", harness.NewIdem(), manual), 422, "thiếu lý do"); r.Code() != "validation_failed" {
		t.Fatalf("thiếu lý do: %s", trim(r.Raw))
	}
	manual["manual_reason"] = "MKG chưa nối tài khoản dịch vụ ở tỉnh này"
	made := must(root.Do(harness.Admin, http.MethodPost, "/v1/htx-anchors", harness.NewIdem(), manual), 201, "lập tay có lý do")
	var reason string
	if err := s.AdminPF().QueryRow(s.Ctx(), `SELECT details->>'manual_reason' FROM pf_party.htx_anchor_event WHERE tenant_id = $1 AND anchor_id = $2
	    AND action = 'provisional_created'`, tid, made.Str("anchor_id")).Scan(&reason); err != nil || reason != "MKG chưa nối tài khoản dịch vụ ở tỉnh này" {
		t.Fatalf("nhật ký thao tác tay: %q %v", reason, err)
	}
	// Vết kiểm toán của MKG: tạo, 409, tra, tạo có org_ref; nhận quyền bị chặn ở kiểm vai nên không ghi.
	var calls int
	if err := s.AdminPF().QueryRow(s.Ctx(), `SELECT count(*) FROM pf_party.htx_anchor_connector_call WHERE tenant_id = $1 AND operation <> 'claim'`, tid).Scan(&calls); err != nil || calls != 4 {
		t.Fatalf("vết kiểm toán: %d %v", calls, err)
	}
}
