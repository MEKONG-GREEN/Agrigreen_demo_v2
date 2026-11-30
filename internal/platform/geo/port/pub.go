package port

// PubSchema là schema view công bố của module cho cap/analytics (pf/metrics) — R-DB-10, ADR-0031 §2, W6.3
// (pf 000124). Mỗi view là HỢP ĐỒNG có phiên bản như port: đổi bảng nội bộ không được làm vỡ view đã công bố;
// đổi cột/ý nghĩa = view v<N+1>_<tên> mới. Chỉ vai r_geo_pub (thành viên: r_metrics) đọc được.
// NDC-CORE-DECOUPLE (#322): plot_event/v1, plot_boundary/v1 (dữ liệu hệ HTX từ W3.3) chuyển sang pf_cooperative_pub;
// layer_geometry/v1 chỉ còn hình học của lõi (facility_event).
//
//ag:pubview pf_geo_pub.layer_geometry v1
const PubSchema = "pf_geo_pub"
