package app

import metricsport "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/metrics/port"

// Job tổng hợp vượt đơn vị trên dữ liệu hệ HTX (W6.4, ADR-0031 §4): hệ HTX khai job đọc view mình công bố, bộ chạy r_agg
// của pf/metrics chạy (gốc lắp ráp cmd/worker -agg-run). Đổi BẤT KỲ phần nào của định nghĩa = phiên bản mới, đi qua
// đề xuất → duyệt bốn mắt; bộ chạy từ chối định nghĩa có băm khác phiên bản đã duyệt mới nhất.

// HarvestByCommune: sản lượng và diện tích khai thu hoạch (bản ghi mới nhất mỗi chuỗi) theo xã × vụ trên mọi đơn
// vị — đầu vào tập dữ liệu dựng sẵn theo xã (ADR-0035) khi k được ký (C-4). v2 (NDC-MKG-CROPCYCLE-PUB #328): view
// chuyển nguyên từ pf_cropcycle_pub sang pf_cooperative_pub, định nghĩa chuyển từ pf/metrics sang hệ HTX; cùng truy vấn.
var HarvestByCommune = metricsport.AggJob{
	ID:      "cc.harvest_by_commune",
	Version: 2,
	Views:   []string{"pf_cooperative_pub.v1_harvest_declaration"},
	Query: `WITH last AS (
	    SELECT DISTINCT ON (stream_key) commune_code, season_year, season_code, mass_kg, area_ha
	      FROM pf_cooperative_pub.v1_harvest_declaration ORDER BY stream_key, seq DESC)
	  SELECT commune_code, season_year::text, upper(season_code), sum(mass_kg)::text, sum(area_ha)::text
	    FROM last GROUP BY 1, 2, 3`,
	Dims:     []string{"commune_code", "season_year", "season_code"},
	Measures: []string{"mass_kg", "area_ha"},
	Purpose:  "Sản lượng, diện tích thu hoạch theo xã và vụ trên mọi đơn vị, ẩn nhóm dưới k (ADR-0035)",
	KMin:     10,
}
