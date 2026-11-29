package e2e

import (
	"net/http"
	"testing"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/tests/e2e/harness"
	"github.com/google/uuid"
)

// NDC-ANCHOR-SERVICE (#316, ADR-0061 mục 2 bước 1–3, bổ sung 30/11): HTTP thật qua assembly — sổ neo ở lõi pf/party (tạo
// Nút HTX, ghi sổ), hệ HTX pf/cooperative (hồ sơ, đếm dữ liệu, đọc trạng thái qua hợp đồng của lõi).
// Tài khoản dịch vụ App KN (vai kn_anchor_sync, không MFA, org_ref = TTKN tỉnh) tạo neo tạm có khóa idempotency, trùng
// MST → 409 kèm existing_anchor_id, tra theo MST; tài khoản dịch vụ App HTX (htx_anchor_sync) tra MST và nhận quyền;
// ngoài phạm vi tỉnh và mọi API khác → 403; nhận quyền → đúng một sự kiện pf.party.htx_anchor.claimed.
func TestConnectorServiceAccount_NDC316(t *testing.T) {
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
	national := must(root.Do(harness.Admin, http.MethodPost, "/v1/orgs", "", map[string]any{"kind": "ttkn_national", "code": "TTKNQG", "name": "TTKN Quốc gia"}), 201, "TTKN QG")
	p92 := must(root.Do(harness.Admin, http.MethodPost, "/v1/orgs", "", map[string]any{"kind": "ttkn_province", "code": "TTKN92", "name": "TTKN TP Cần Thơ",
		"admin_unit_code": provCT, "parent_ref": str(obj(national.Body, "org"), "ref")}), 201, "TTKN tỉnh")
	svc := s.User(harness.UserSpec{Tenant: tid, Org: uuid.MustParse(str(obj(p92.Body, "org"), "ref")), Roles: []string{"kn_anchor_sync"}})

	body := map[string]any{"name": "HTX Bộ nối Ninh Kiều", "admin_unit_code": communeNK, "mst": "1800-316-316"}
	key := harness.NewIdem()
	first := must(svc.Do(harness.App, http.MethodPost, "/v1/connector/htx-anchors", key, body), 201, "tạo neo tạm")
	if first.Str("created_by") != "kn" || first.Str("mst") != "1800316316" || first.Str("status") != "provisional" || first.Str("confirmation_status") != "unconfirmed" {
		t.Fatalf("neo tạm: %s", trim(first.Raw))
	}
	again := svc.Do(harness.App, http.MethodPost, "/v1/connector/htx-anchors", key, body)
	if (again.Status != 200 && again.Status != 201) || again.Str("anchor_id") != first.Str("anchor_id") || again.Str("org_ref") != first.Str("org_ref") {
		t.Fatalf("gọi lại cùng khóa: %d %s", again.Status, trim(again.Raw))
	}
	dup := must(svc.Do(harness.App, http.MethodPost, "/v1/connector/htx-anchors", "", body), 409, "trùng MST")
	if dup.Code() != "cooperative.htx_anchor_mst_taken" || dup.Str("existing_anchor_id") != first.Str("anchor_id") {
		t.Fatalf("409 phải kèm existing_anchor_id: %s", trim(dup.Raw))
	}
	found := must(svc.Do(harness.App, http.MethodGet, "/v1/connector/htx-anchors?mst=1800%20316%20316", "", nil), 200, "tra MST")
	if found.Str("anchor_id") != first.Str("anchor_id") {
		t.Fatalf("tra MST: %s", trim(found.Raw))
	}
	must(svc.Do(harness.App, http.MethodGet, "/v1/connector/htx-anchors?mst=1800999999", "", nil), 404, "MST chưa có neo")
	// Nút HTX do party tạo: hồ sơ có MST, không người đại diện, chỉ một HTX.
	profile := must(root.Do(harness.App, http.MethodGet, "/v1/cooperatives/"+first.Str("org_ref"), "", nil), 200, "hồ sơ HTX")
	if profile.Str("tax_code") != "1800316316" || profile.Str("representative_ref") != "" {
		t.Fatalf("hồ sơ: %s", trim(profile.Raw))
	}
	// Xã ngoài phạm vi tỉnh của org_ref, hoặc token không có org_ref → 403.
	other := map[string]any{"name": "HTX Long Xuyên", "admin_unit_code": communeLX, "mst": "1800316317"}
	must(svc.Do(harness.App, http.MethodPost, "/v1/connector/htx-anchors", "", other), 403, "ngoài phạm vi tỉnh")
	noOrg := s.User(harness.UserSpec{Tenant: tid, Roles: []string{"kn_anchor_sync"}})
	must(noOrg.Do(harness.App, http.MethodPost, "/v1/connector/htx-anchors", "", map[string]any{"name": "HTX X", "admin_unit_code": communeNK}), 403, "không org_ref")

	// Scope hẹp: mọi API khác từ chối tài khoản dịch vụ.
	for _, c := range []struct {
		sf     harness.Surface
		method string
		path   string
		body   any
	}{
		{harness.App, http.MethodGet, "/v1/cooperatives", nil},
		{harness.App, http.MethodGet, "/v1/cooperatives/" + first.Str("org_ref"), nil},
		{harness.App, http.MethodGet, "/v1/partner/grants", nil},
		{harness.App, http.MethodGet, "/v1/orgs", nil},
		{harness.Admin, http.MethodGet, "/v1/htx-anchors", nil},
		{harness.Admin, http.MethodPost, "/v1/htx-anchors", map[string]any{"created_by": "kn", "org_ref": first.Str("org_ref")}},
		{harness.Admin, http.MethodPost, "/v1/orgs", map[string]any{"kind": "cooperative", "name": "HTX Y", "admin_unit_code": communeNK}},
		{harness.Admin, http.MethodPost, "/v1/htx-anchors/" + first.Str("anchor_id") + "/claim", map[string]any{"account_ref": uuid.NewString(),
			"verified_mst": "1800316316", "verification_ref": "CV-316"}},
	} {
		if r := svc.Do(c.sf, c.method, c.path, "", c.body); r.Status != http.StatusForbidden {
			t.Errorf("tài khoản dịch vụ gọi %s %s: %d %s", c.method, c.path, r.Status, trim(r.Raw))
		}
	}

	// Tài khoản dịch vụ App HTX: tra MST, nhận quyền; không lập neo tạm, không gọi Admin API. Nhận quyền → đúng một sự
	// kiện pf.party.htx_anchor.claimed; gọi lại (Admin API cùng tài khoản + Nút) lũy đẳng; bộ nối KN thấy "Đã xác nhận".
	htx := s.User(harness.UserSpec{Tenant: tid, Roles: []string{"htx_anchor_sync"}})
	must(htx.Do(harness.App, http.MethodGet, "/v1/connector/htx-anchors?mst=1800316316", "", nil), 200, "HTX tra MST")
	must(htx.Do(harness.App, http.MethodPost, "/v1/connector/htx-anchors", "", body), 403, "HTX lập neo tạm")
	must(htx.Do(harness.Admin, http.MethodGet, "/v1/htx-anchors", "", nil), 403, "HTX gọi Admin API")
	claim := map[string]any{"account_ref": uuid.NewString(), "verified_mst": "1800316316", "verification_ref": "CV-316/TCT"}
	must(svc.Do(harness.App, http.MethodPost, "/v1/connector/htx-anchors/"+first.Str("anchor_id")+"/claim", "", claim), 403, "KN nhận quyền")
	rep := must(htx.Do(harness.App, http.MethodPost, "/v1/connector/htx-anchors/"+first.Str("anchor_id")+"/claim", "", claim), 200, "HTX nhận quyền")
	if rep.Str("event_id") == "" {
		t.Fatalf("báo cáo nhận quyền: %s", trim(rep.Raw))
	}
	must(root.Do(harness.Admin, http.MethodPost, "/v1/htx-anchors/"+first.Str("anchor_id")+"/claim", "", claim), 200, "nhận quyền lại (Admin)")
	var events, calls int
	if err := s.AdminPF().QueryRow(s.Ctx(), `SELECT count(*) FROM shared.outbox WHERE tenant_id = $1 AND event_type = 'pf.party.htx_anchor.claimed'
	    AND payload->>'anchor_id' = $2`, tid, first.Str("anchor_id")).Scan(&events); err != nil || events != 1 {
		t.Fatalf("sự kiện nhận quyền: %d %v", events, err)
	}
	// Hồ sơ HTX (hệ HTX đọc trạng thái từ hợp đồng của lõi) sang "Đã xác nhận".
	if p := must(root.Do(harness.App, http.MethodGet, "/v1/cooperatives/"+first.Str("org_ref"), "", nil), 200, "hồ sơ sau nhận quyền"); p.Str("confirmation_status") != "confirmed" {
		t.Fatalf("hồ sơ sau nhận quyền: %s", trim(p.Raw))
	}
	if got := must(svc.Do(harness.App, http.MethodGet, "/v1/connector/htx-anchors?mst=1800316316", "", nil), 200, "tra sau nhận quyền"); got.Str("status") != "claimed" ||
		got.Str("confirmation_status") != "confirmed" {
		t.Fatalf("sau nhận quyền: %s", trim(got.Raw))
	}
	// Vết kiểm toán: mỗi lời gọi đã qua kiểm vai một dòng — KN: tạo, 409, tra ×3, ngoài phạm vi ×2; HTX: tra, nhận quyền.
	// Gọi lại cùng Idempotency-Key do middleware trả phản hồi đã lưu; lời gọi bị chặn ở kiểm vai (403) không phải lời gọi
	// trong scope của vai đó.
	if err := s.AdminPF().QueryRow(s.Ctx(), `SELECT count(*) FROM pf_party.htx_anchor_connector_call WHERE tenant_id = $1`, tid).Scan(&calls); err != nil || calls != 9 {
		t.Fatalf("vết kiểm toán: %d %v", calls, err)
	}
}
