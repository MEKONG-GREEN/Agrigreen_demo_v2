// Package domain: quy tắc thuần của pf/cropcycle — từ NDC-MKG-VALVE-BILATERAL (#330) chỉ còn định dạng ngày của lịch sử
// van thu gom (quy tắc phản hồi, sản phẩm collection_volume ở sổ song phương của lõi). Không phụ thuộc hạ tầng; không
// đọc đồng hồ (R-12).
package domain

import "time"

// FormatDay trả YYYY-MM-DD.
func FormatDay(d time.Time) string { return d.Format(time.DateOnly) }
