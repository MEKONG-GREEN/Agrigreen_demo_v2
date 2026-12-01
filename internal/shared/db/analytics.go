package db

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/tenant"
)

// AnalyticsPool chọn pool đọc phân tích (R-DB-10 §22.1): bản sao chỉ đọc (AG_DB_REPLICA_URL) khi đã nối VÀ đã phát lại
// giao dịch tới mốc cutoff (pg_last_xact_replay_timestamp() ≥ cutoff) — giá trị ngày D đã ghi sổ không được thiếu dòng
// ghi nhận trước Cutoff(D) chỉ vì bản sao trễ; không thì primary. DSN trỏ vào primary (không ở chế độ phục hồi) → dùng
// luôn. Lỗi kiểm tra → primary (ghi cảnh báo). replica nil → primary. event là tiền tố sự kiện log (vd "metrics").
func AnalyticsPool(ctx context.Context, primary, replica tenant.Beginner, cutoff time.Time, log *slog.Logger, event string) tenant.Beginner {
	if replica == nil {
		return primary
	}
	var recovery bool
	var replay *time.Time
	tx, err := replica.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err == nil {
		err = tx.QueryRow(ctx, `SELECT pg_is_in_recovery(), pg_last_xact_replay_timestamp()`).Scan(&recovery, &replay)
		_ = tx.Rollback(ctx)
	}
	switch {
	case err != nil:
		if log != nil {
			log.Warn("bản sao chỉ đọc không dùng được — đọc primary", "event", event+".replica_fallback", "error", err.Error())
		}
		return primary
	case !recovery, replay != nil && !replay.Before(cutoff):
		return replica
	}
	if log != nil {
		log.Info("bản sao chỉ đọc chưa phát lại tới cutoff — đọc primary", "event", event+".replica_lagging",
			"cutoff", cutoff.UTC().Format(time.RFC3339), "replay", replay)
	}
	return primary
}
