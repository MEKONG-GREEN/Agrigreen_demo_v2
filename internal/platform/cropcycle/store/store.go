// Package store: SQL CHỈ ĐỌC của pf/cropcycle — lịch sử van thu gom collection_* (pf 000040). Van đóng từ
// NDC-MKG-VALVE-BILATERAL (#330): bảng thu quyền ghi (pf 20261201030003); lịch gom, bảng kê, phản hồi mới ở sổ song
// phương của lõi. Chỉ chạy trong giao dịch dưới vai r_cropcycle (R-05) có ngữ cảnh tenant (tenant.WithTenantTx) — RLS
// áp dụng. Tham số luôn ép kiểu tường minh vì pool dùng chế độ thực thi của PgBouncer (QueryExecModeExec).
package store

func strs(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
