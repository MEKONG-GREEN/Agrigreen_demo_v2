package e2e

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/tests/e2e/harness"
)

// square là thửa vuông WGS84 cạnh d độ quanh (lon, lat) ở Cần Thơ.
func square(lon, lat, d float64) map[string]any {
	return map[string]any{"type": "Polygon", "coordinates": [][][]float64{{{lon, lat}, {lon + d, lat}, {lon + d, lat + d}, {lon, lat + d}, {lon, lat}}}}
}

// NDC-GEO-PLOT-IMPORT (#319, ADR-0061 mục 3, bổ sung 30/11): HTTP thật qua assembly — phần nối KN ↔ lõi. Bộ nối App KN lập
// neo tạm ở sổ định danh lõi (pf/party), hệ HTX nhận quyền, rồi bộ nối chuyển thửa vào lớp hình học dùng chung pf/geo
// (pf_geo.shared_plot) — geo đọc trạng thái neo qua cổng partyport.HTXAnchors, không đọc bảng của hệ nào.
// Nghiệm thu: neo chưa nhận quyền bị từ chối, hình học lỗi bị từ chối có lý do, nhập lại không tạo trùng, số liệu đối soát
// khớp (biên bản trả về = biên bản lưu = bảng thửa), mỗi lời gọi một dòng biên bản, lớp bản đồ chung đọc từ đây.
func TestSharedPlotImport_NDC319(t *testing.T) {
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
	// Client agrigreen-kn-connector (#320): kn_anchor_sync + kn_plot_import, org_ref = TTKN tỉnh.
	kn := s.User(harness.UserSpec{Tenant: tid, Org: uuid.MustParse(str(obj(p92.Body, "org"), "ref")), Roles: []string{"kn_anchor_sync", "kn_plot_import"}})
	anchor := must(kn.Do(harness.App, http.MethodPost, "/v1/connector/htx-anchors", harness.NewIdem(),
		map[string]any{"name": "HTX Thửa dùng chung", "admin_unit_code": communeNK, "mst": "1800319319"}), 201, "neo tạm")
	aid := anchor.Str("anchor_id")

	p1, p2 := square(105.7700, 10.0300, 0.001), square(105.7720, 10.0300, 0.001)
	imp := func(u *harness.User, plots ...map[string]any) harness.Resp {
		return u.Do(harness.App, http.MethodPost, "/v1/connector/geo/plot-imports", harness.NewIdem(), map[string]any{"anchor_id": aid, "plots": plots})
	}
	plot := func(ref string, g any, area any) map[string]any {
		return map[string]any{"source_ref": ref, "geometry": g, "area_ha": area}
	}

	// 1. Neo lạ → 404; neo chưa nhận quyền → 409 (không nhập thửa nào).
	if r := must(kn.Do(harness.App, http.MethodPost, "/v1/connector/geo/plot-imports", harness.NewIdem(),
		map[string]any{"anchor_id": uuid.NewString(), "plots": []any{plot("P1", p1, "1.2200")}}), 404, "neo lạ"); r.Code() != "geo.anchor_not_found" {
		t.Fatalf("neo lạ: %s", trim(r.Raw))
	}
	if r := must(imp(kn, plot("P1", p1, "1.2200")), 409, "neo chưa nhận quyền"); r.Code() != "geo.anchor_not_claimed" {
		t.Fatalf("neo chưa nhận quyền: %s", trim(r.Raw))
	}

	// 2. HTX nhận quyền ở sổ định danh lõi.
	htx := s.User(harness.UserSpec{Tenant: tid, Roles: []string{"htx_anchor_sync", "htx_plot_import"}})
	must(htx.Do(harness.App, http.MethodPost, "/v1/connector/htx-anchors/"+aid+"/claim", "",
		map[string]any{"account_ref": uuid.NewString(), "verified_mst": "1800319319", "verification_ref": "CV-319/TCT"}), 200, "nhận quyền")

	// 3. Lô hỗn hợp: 2 thửa đúng, 6 thửa bị từ chối kèm lý do.
	bowtie := map[string]any{"type": "Polygon", "coordinates": [][][]float64{{{105.78, 10.03}, {105.781, 10.031}, {105.781, 10.03}, {105.78, 10.031}, {105.78, 10.03}}}}
	rep := must(imp(kn,
		plot("P1", p1, "1.2200"),
		plot("P2", p2, "1.2000"),
		plot("P3", bowtie, "0.5000"),                         // tự cắt → invalid_geometry (ST_IsValidReason)
		plot("P4", square(105.79, 10.03, 0.001), "1e100000"), // diện tích sai cú pháp → invalid_area
		plot("P1", p1, "1.2200"),                             // lặp trong lô
		plot("P 6", p1, "0.3000"),                            // mã nguồn sai
		plot("P7", map[string]any{"type": "Point", "coordinates": []float64{105.77, 10.03}}, "0.1000"), // không phải vùng
		plot("P8", square(105.80, 10.03, 0.001), 1.5),                                                  // số JSON (không phải chuỗi) → invalid_area
	), 200, "nhập lô")
	tally := func(r harness.Resp, k string) (float64, string) {
		m := obj(r.Body, k)
		n, _ := m["count"].(float64)
		return n, str(m, "area_ha")
	}
	check := func(r harness.Resp, k string, n float64, area string) {
		t.Helper()
		if gn, ga := tally(r, k); gn != n || ga != area {
			t.Fatalf("%s: muốn %v/%s, nhận %v/%s — %s", k, n, area, gn, ga, trim(r.Raw))
		}
	}
	// nhận = 8 thửa, diện tích khai hợp lệ 1.22+1.2+0.5+1.22+0.3+0.1 = 4.54; nhập mới 2 (2.42); từ chối 6 (2.12).
	check(rep, "received", 8, "4.5400")
	check(rep, "accepted", 2, "2.4200")
	check(rep, "replayed", 0, "0.0000")
	check(rep, "rejected", 6, "2.1200")
	if rep.Str("source") != "kn" || rep.Str("org_ref") != anchor.Str("org_ref") || str(obj(rep.Body, "accepted"), "geom_area_ha") == "0.0000" {
		t.Fatalf("biên bản: %s", trim(rep.Raw))
	}
	reasons := map[string]string{}
	for _, it := range rep.Items("rejections") {
		reasons[fmt.Sprint(it["source_ref"])+"#"+fmt.Sprint(it["reason"])] = fmt.Sprint(it["detail"])
	}
	for _, want := range []string{"P3#invalid_geometry", "P4#invalid_area", "P1#duplicate_in_batch", "P 6#invalid_source_ref", "P7#invalid_geometry", "P8#invalid_area"} {
		if reasons[want] == "" {
			t.Fatalf("thiếu từ chối %s: %v", want, reasons)
		}
	}
	if d := reasons["P3#invalid_geometry"]; len(d) < 20 {
		t.Fatalf("hình tự cắt phải kèm lý do PostGIS: %q", d)
	}
	ids := map[string]string{}
	for _, it := range rep.Items("plots") {
		ids[fmt.Sprint(it["source_ref"])] = fmt.Sprint(it["plot_id"])
	}

	// 4. Nhập lại → đã có, cùng plot_id, không tạo trùng; cùng mã khác hình → source_ref_conflict.
	again := must(imp(kn, plot("P1", p1, "1.2200"), plot("P2", p2, "1.2000"), plot("P2b", p2, "1.2000")), 200, "nhập lại")
	check(again, "received", 3, "3.6200")
	check(again, "accepted", 1, "1.2000")
	check(again, "replayed", 2, "2.4200")
	for _, it := range again.Items("plots") {
		if ref := fmt.Sprint(it["source_ref"]); ref != "P2b" && (it["status"] != "replayed" || fmt.Sprint(it["plot_id"]) != ids[ref]) {
			t.Fatalf("nhập lại %s: %v", ref, it)
		}
	}
	clash := must(imp(kn, plot("P1", p2, "1.2000")), 200, "cùng mã khác hình")
	check(clash, "rejected", 1, "1.2000")
	if it := clash.Items("rejections"); len(it) != 1 || it[0]["reason"] != "source_ref_conflict" {
		t.Fatalf("cùng mã khác hình: %s", trim(clash.Raw))
	}

	// 5. Hệ HTX đẩy thửa (nguồn htx, cùng mã P1 không đụng nguồn kn).
	h := must(imp(htx, plot("P1", square(105.7740, 10.0300, 0.001), "1.2100")), 200, "HTX đẩy thửa")
	if h.Str("source") != "htx" {
		t.Fatalf("nguồn htx: %s", trim(h.Raw))
	}
	check(h, "accepted", 1, "1.2100")

	// 6. Đối soát với DB: thửa theo nguồn, mỗi lời gọi đã qua kiểm vai một dòng biên bản, tổng biên bản khớp bảng thửa.
	db := s.AdminPF()
	var knPlots, htxPlots, calls, accepted int
	var orgOK bool
	var acceptedArea, plotArea string
	if err := db.QueryRow(s.Ctx(), `SELECT count(*) FILTER (WHERE source = 'kn'), count(*) FILTER (WHERE source = 'htx'),
	    bool_and(org_ref = $2::uuid AND anchor_id = $3::uuid) FROM pf_geo.shared_plot WHERE tenant_id = $1`,
		tid, anchor.Str("org_ref"), aid).Scan(&knPlots, &htxPlots, &orgOK); err != nil || knPlots != 3 || htxPlots != 1 || !orgOK {
		t.Fatalf("bảng thửa: kn %d htx %d gắn neo %v %v", knPlots, htxPlots, orgOK, err)
	}
	if err := db.QueryRow(s.Ctx(), `SELECT count(*), coalesce(sum(accepted), 0), coalesce(sum(accepted_area_ha), 0)::numeric(18,4)::text
	    FROM pf_geo.shared_plot_import WHERE tenant_id = $1`, tid).Scan(&calls, &accepted, &acceptedArea); err != nil || calls != 6 || accepted != 4 {
		t.Fatalf("biên bản: %d lời gọi, %d nhập mới %v", calls, accepted, err)
	}
	if err := db.QueryRow(s.Ctx(), `SELECT sum(declared_area_ha)::numeric(18,4)::text FROM pf_geo.shared_plot WHERE tenant_id = $1`, tid).Scan(&plotArea); err != nil || plotArea != acceptedArea || plotArea != "4.8300" {
		t.Fatalf("diện tích: biên bản %s, bảng thửa %s %v", acceptedArea, plotArea, err)
	}
	var outcomes string
	if err := db.QueryRow(s.Ctx(), `SELECT string_agg(outcome, ',' ORDER BY outcome) FROM pf_geo.shared_plot_import WHERE tenant_id = $1`, tid).Scan(&outcomes); err != nil ||
		outcomes != "completed,completed,completed,completed,geo.anchor_not_claimed,geo.anchor_not_found" {
		t.Fatalf("kết cục biên bản: %q %v", outcomes, err)
	}
	// Chuyển một lần: không sửa, không xóa.
	if _, err := db.Exec(s.Ctx(), `UPDATE pf_geo.shared_plot SET declared_area_ha = 9 WHERE tenant_id = $1`, tid); err == nil {
		t.Fatal("pf_geo.shared_plot phải chặn UPDATE")
	}

	// 7. Lớp bản đồ chung đọc từ đây (toàn quốc thấy cả hai nguồn); tài khoản dịch vụ nhập không đọc được bản đồ, không
	// gọi được API khác.
	bbox := "/v1/geo/layers?bbox=105.76,10.02,105.79,10.04&zoom=16&layers=shared_plots"
	layer := must(root.Do(harness.App, http.MethodGet, bbox, "", nil), 200, "lớp thửa dùng chung")
	if fs, _ := obj(layer.Body, "shared_plots")["features"].([]any); len(fs) != 4 {
		t.Fatalf("lớp thửa dùng chung: %s", trim(layer.Raw))
	}
	if low := must(root.Do(harness.App, http.MethodGet, "/v1/geo/layers?bbox=105.76,10.02,105.79,10.04&zoom=8&layers=shared_plots", "", nil), 200, "zoom xa"); low.Body["shared_plots"] != nil {
		t.Fatalf("zoom xa không tải thửa: %s", trim(low.Raw))
	}
	for _, path := range []string{bbox, "/v1/cooperatives", "/v1/orgs"} {
		if r := kn.Do(harness.App, http.MethodGet, path, "", nil); r.Status != http.StatusForbidden {
			t.Errorf("bộ nối KN gọi %s: %d %s", path, r.Status, trim(r.Raw))
		}
	}
	noRole := s.User(harness.UserSpec{Tenant: tid, Roles: []string{"kn_anchor_sync"}})
	must(noRole.Do(harness.App, http.MethodPost, "/v1/connector/geo/plot-imports", harness.NewIdem(), map[string]any{"anchor_id": aid, "plots": []any{plot("P9", p1, "1")}}), 403, "thiếu vai nhập thửa")
}
