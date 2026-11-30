package port

// AggJob là một phiên bản định nghĩa job tổng hợp vượt đơn vị (W6.4, ADR-0031 §4, R-DB-11) — DTO; quy tắc kiểm, băm
// định nghĩa và bộ chạy (vai r_agg) ở pf/metrics. Hệ chủ dữ liệu khai job đọc view _pub của mình (vd hệ HTX:
// cc.harvest_by_commune, NDC-MKG-CROPCYCLE-PUB #328), gốc lắp ráp đưa job cho bộ chạy — lõi không chứa SQL đọc view
// của hệ.
//
// Query chạy dưới vai tổng hợp trong lát của MỘT tenant (app.tenant_id đặt bởi bộ chạy), chỉ đọc các view trong
// Views; trả len(Dims) cột text (chiều nhóm) rồi len(Measures) cột text số thập phân (cộng dồn qua tenant).
type AggJob struct {
	ID       string   // '<miền>.<tên>', vd cc.harvest_by_commune
	Version  int      // tăng khi đổi bất kỳ phần nào của định nghĩa
	Views    []string // view _pub đọc: pf_<module>_pub.v<N>_<tên>
	Query    string
	Dims     []string
	Measures []string
	Purpose  string // mục đích (10–500 ký tự)
	KMin     int    // k của job — không nhỏ hơn ngưỡng đã ký (k sàn)
}
