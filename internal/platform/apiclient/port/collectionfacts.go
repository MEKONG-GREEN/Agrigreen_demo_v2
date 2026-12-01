package port

// Dữ kiện HTX cho sản phẩm dữ liệu collection_volume và nguồn ô thô của feed (harvest_progress_by_commune,
// collection_volume_by_commune) tính ở LÕI (NDC-MKG-VALVE-BILATERAL #330, báo cáo #324 D-01): lõi khai cổng, HỆ HTX cài
// (đọc dữ liệu của chính nó), gốc lắp ráp nối — lõi không đọc bảng hay import port của hệ HTX. Mọi lời gọi chạy ở tenant
// chủ dữ liệu (tenant.WithID trong ctx). Kiểu chỉ thư viện chuẩn + uuid + decimal.

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// PlotFact là dữ kiện của một thửa cho ô tổng hợp: xã, nông hộ (Nil = chưa gán, không đếm vào k) và diện tích.
type PlotFact struct {
	Ref          uuid.UUID
	CommuneCode  string
	HouseholdRef uuid.UUID
	AreaHa       decimal.Decimal
}

// SeasonCode là mã vụ và năm của một vụ.
type SeasonCode struct {
	SeasonCode string
	SeasonYear int
}

// SeasonProgressFact là tiến độ một vụ chưa hủy cho harvest_progress_by_commune.
type SeasonProgressFact struct {
	CommuneCode         string
	SeasonCode          string
	SeasonYear          int
	HouseholdRef        *uuid.UUID
	AreaHa              decimal.Decimal
	Completed           bool
	ExpectedHarvestDate time.Time
}

// CollectionFacts là cổng dữ kiện thửa và vụ do hệ HTX cài cho phép tổng hợp ở lõi.
type CollectionFacts interface {
	// PlotFacts đọc thửa theo lô; thửa không có bị bỏ khỏi kết quả.
	PlotFacts(ctx context.Context, refs []uuid.UUID) (map[uuid.UUID]PlotFact, error)
	// SeasonCodes đọc mã vụ theo lô; vụ không có bị bỏ khỏi kết quả.
	SeasonCodes(ctx context.Context, refs []uuid.UUID) (map[uuid.UUID]SeasonCode, error)
	// SeasonProgress trả tiến độ mọi vụ chưa hủy tại asOf.
	SeasonProgress(ctx context.Context, asOf time.Time) ([]SeasonProgressFact, error)
}
