package store

// Con trỏ thông báo bản ghi song phương mới (pf_apiclient.bilateral_notify_cursor, pf 20261202030000 — #338).

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// LockNotifyCursor khóa (tạo nếu chưa có, last_seq = 0) con trỏ của cặp trong tenant chủ tid và trả last_seq. Giữ khóa
// dòng tới hết giao dịch: hai lượt chạy đồng thời của cùng cặp nối tiếp nhau.
func LockNotifyCursor(ctx context.Context, tx pgx.Tx, tid, pair uuid.UUID) (int64, error) {
	if _, err := tx.Exec(ctx, `INSERT INTO pf_apiclient.bilateral_notify_cursor (tenant_id, pair_id, last_seq)
	  VALUES ($1::uuid, $2::uuid, 0) ON CONFLICT DO NOTHING`, tid, pair); err != nil {
		return 0, err
	}
	var last int64
	err := tx.QueryRow(ctx, `SELECT last_seq FROM pf_apiclient.bilateral_notify_cursor WHERE tenant_id = $1::uuid AND pair_id = $2::uuid
	  FOR UPDATE`, tid, pair).Scan(&last)
	return last, err
}

// SetNotifyCursor nâng con trỏ của cặp (đã khóa bằng LockNotifyCursor).
func SetNotifyCursor(ctx context.Context, tx pgx.Tx, tid, pair uuid.UUID, seq int64, at time.Time) error {
	_, err := tx.Exec(ctx, `UPDATE pf_apiclient.bilateral_notify_cursor SET last_seq = $3::bigint, updated_at = $4::timestamptz
	  WHERE tenant_id = $1::uuid AND pair_id = $2::uuid`, tid, pair, seq, at.UTC())
	return err
}

// NotifyParties trả (tenant chủ, Nút HTX) có cặp — pool vai ag_ops_jobs (xuyên tenant, chỉ hai cột định danh).
func NotifyParties(ctx context.Context, pool *pgxpool.Pool) ([][2]uuid.UUID, error) {
	rows, err := pool.Query(ctx, `SELECT DISTINCT tenant_id, htx_node_id FROM pf_apiclient.bilateral_pair_event ORDER BY 1, 2`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out [][2]uuid.UUID
	for rows.Next() {
		var p [2]uuid.UUID
		if err := rows.Scan(&p[0], &p[1]); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
