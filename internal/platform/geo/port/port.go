// Package port là giao diện công khai DUY NHẤT của module pf/geo mà module khác
// được import (R-02): vai, sự kiện, log GPS, hub MKG, lớp bản đồ. Thửa và ranh giới HTX
// chuyển sang pf/cooperative ở W3.3 (cooperative/port) — geo khai interface cho phần
// nó cần (coop.go), gốc lắp ráp nối.
package port

// Vai nghiệp vụ của module (tên vai trong Keycloak). plot_editor, plot_viewer do pf/cooperative khai (W3.3);
// geo vẫn nhận hai vai đó khi đọc lớp nền (kho/Hub, đường bộ, log GPS).
const (
	// RoleGeoAdmin: Admin API — nhập ranh giới hành chính, kho/Hub, đường bộ, sức chứa; pf/cooperative kiểm
	// vai này cho nhập tệp ranh giới thửa và ranh giới HTX.
	RoleGeoAdmin = "geo_admin"
	// RoleMapConsumer: ứng dụng tiêu thụ (TMS — mkg/logistics) đọc bản đồ chuẩn hóa chỉ đọc
	// GET /v1/geo/standard-map bằng tài khoản dịch vụ (GIS US-INT-02 / FN-17). Chỉ lớp nền
	// không định danh (ranh giới hành chính, HTX, kho/Hub, đường bộ, đường thủy) — không có thửa.
	RoleMapConsumer = "map_consumer"
	// RoleCoopManager là vai quản lý HTX (khai ở pf/party). Người gọi có vai này chỉ thấy
	// kho/Hub, log GPS gắn với chính HTX mình (Principal.OrgRef).
	RoleCoopManager = "coop_manager"
	// RoleExtensionPlotImport: tài khoản dịch vụ bộ nối App KN (client agrigreen-kn-connector, #320) — CHỈ nhập thửa của HTX
	// vừa nhận quyền vào lớp hình học dùng chung (POST /v1/connector/geo/plot-imports, nguồn kn; #319, ADR-0061 mục 3).
	RoleExtensionPlotImport = "kn_plot_import"
	// RoleHTXPlotImport: tài khoản dịch vụ hệ HTX (client realm htx ở #323) — CHỈ đẩy thửa HTX được phép chia sẻ vào lớp
	// hình học dùng chung (nguồn htx; #319).
	RoleHTXPlotImport = "htx_plot_import"
)
