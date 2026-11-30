package port

// Hồ sơ HTX dùng chung cho bên nhận (NDC-SHARE-FIELD-SCOPE, #317; ADR-0061 phụ lục A, bổ sung 30/11): lõi (pf/party)
// gác bằng cấp quyền htx_profile, còn dữ liệu do hệ HTX (pf/cooperative) đưa xuống qua cổng SharedHTXData — lõi không
// đọc bảng hay view của hệ HTX. Gốc lắp ráp nối (party.Module.UseSharedHTX).

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// SharedConfirmation là trạng thái nhận quyền của Nút HTX (nhóm 0).
type SharedConfirmation struct {
	Confirmed bool
	ClaimedAt *time.Time
}

// SharedProfile là nhóm 1 "profile".
type SharedProfile struct {
	HeadOffice       *string
	EstablishedOn    *time.Time
	AreaHa, Lat, Lon *decimal.Decimal
	MemberHouseholds int64
	UpdatedAt        time.Time
}

// SharedSeason là một dòng vụ đang mở gộp theo vụ × năm × giống (nhóm 2).
type SharedSeason struct {
	SeasonCode            string
	SeasonYear            int
	VarietyCode           string
	Seasons               int64
	AreaHa                decimal.Decimal
	FirstSowingDate       time.Time
	LastExpectedHarvestOn time.Time
	ExpectedKg, ActualKg  *decimal.Decimal
	SOPSteps, SOPDone     int64
}

// SharedProduction là nhóm 2 "production": tổng thửa và vụ đang mở.
type SharedProduction struct {
	PlotCount  int64
	PlotAreaHa decimal.Decimal
	Seasons    []SharedSeason
}

// SharedPlot là một thửa của HTX (nhóm 3 "plots") — không hình học, không hộ.
type SharedPlot struct {
	Ref         uuid.UUID
	CommuneCode string
	Status      string
	AreaHa      decimal.Decimal
}

// SharedHTX là dữ liệu hệ HTX của một Nút HTX ở một lần đọc. Nhóm 1–3: nil = không được xin.
type SharedHTX struct {
	Confirmation SharedConfirmation
	// Profile: HTX chưa có hồ sơ → bản rỗng (nhóm được cấp, trường rỗng).
	Profile    *SharedProfile
	Production *SharedProduction
	Plots      []SharedPlot
}

// SharedHTXData cho hợp đồng đọc hồ sơ HTX của lõi: hệ HTX đọc dữ liệu của mình về Nút coop trong tenant của context
// (tenant bên cấp — pf/party đổi bằng tenant.WithGrant với bằng chứng của cấp quyền đã kiểm). Luôn trả nhóm 0; nhóm
// 1–3 chỉ đọc khi có trong groups (FieldGroupProfile, FieldGroupProduction, FieldGroupPlots; giá trị khác bỏ qua).
// Không kiểm vai/cấp quyền — pf/party đã kiểm.
type SharedHTXData interface {
	SharedHTX(ctx context.Context, coop uuid.UUID, groups []string) (SharedHTX, error)
}
