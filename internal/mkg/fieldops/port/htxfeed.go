package port

import (
	"context"

	"github.com/google/uuid"
)

// ---------------------------------------------------------------------------
// ADR-0020 (thêm vào, không đổi phần đã đóng băng): ngày của vụ trên thửa, đọc qua bề mặt đối tác
// /v1/partner/season-harvest-dates (cấp quyền season_harvest_dates) — nguồn cho quy tắc proto
// FM-01/02 (không cuộn trước ngày gặt; hạn cuộn sau gặt) — dùng ở app/harvest.go (mkg 000012).
// ---------------------------------------------------------------------------

// SeasonDates là ngày gieo / thu hoạch của một vụ trên thửa (không nông hộ, không sản lượng).
type SeasonDates struct {
	SeasonRef           uuid.UUID
	PlotRef             uuid.UUID
	SeasonCode          string
	SeasonYear          int
	SowingDate          string // YYYY-MM-DD
	ExpectedHarvestDate string
	HarvestOpenDate     string
	Status              string // open | completed | cancelled
}

// HarvestCalendar trả các vụ của một thửa. Lỗi như PlatformDirectory.
type HarvestCalendar interface {
	PlotSeasons(ctx context.Context, plotRef uuid.UUID) ([]SeasonDates, error)
}
