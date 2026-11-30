package port

// PubSchema là schema view công bố của module cho cap/analytics (pf/metrics) — R-DB-10, ADR-0031 §2, W6.3
// (pf 000124). Mỗi view là HỢP ĐỒNG có phiên bản như port: đổi bảng nội bộ không được làm vỡ view đã công bố;
// đổi cột/ý nghĩa = view v<N+1>_<tên> mới. Chỉ vai r_cropcycle_pub (thành viên: r_metrics) đọc được.
//
// NDC-MKG-CROPCYCLE-PUB (#328, báo cáo #324 D-11): v1_season_event, v1_harvest_declaration đọc bảng HTX pf_coop (W3.3)
// nên chuyển nguyên sang pf_cooperative_pub (pf 20261201014000, hệ HTX công bố); schema này hiện không còn view nào.
const PubSchema = "pf_cropcycle_pub"
