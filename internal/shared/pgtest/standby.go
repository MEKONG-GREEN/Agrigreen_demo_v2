package pgtest

import (
	"context"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
)

// Beginner là tenant.Beginner (pgtest không import tenant).
type Beginner interface {
	BeginTx(ctx context.Context, opts pgx.TxOptions) (pgx.Tx, error)
}

// Standby giả lập bản sao chỉ đọc trên một pool thật (#336): câu kiểm trạng thái (pg_is_in_recovery(),
// pg_last_xact_replay_timestamp()) trả "đang phục hồi" với mốc Replay; truy vấn khác chạy trên pool thật và được đếm
// (Reads) — kiểm thử biết truy vấn đọc đi vào bản sao hay primary.
type Standby struct {
	DB     Beginner
	Replay time.Time
	reads  atomic.Int64
}

// Reads là số truy vấn (không kể câu kiểm trạng thái) đã chạy trên bản sao.
func (s *Standby) Reads() int64 { return s.reads.Load() }

// BeginTx thực hiện tenant.Beginner.
func (s *Standby) BeginTx(ctx context.Context, opts pgx.TxOptions) (pgx.Tx, error) {
	tx, err := s.DB.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	return standbyTx{Tx: tx, s: s}, nil
}

type standbyTx struct {
	pgx.Tx
	s *Standby
}

func (t standbyTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if strings.Contains(sql, "pg_is_in_recovery()") {
		return statusRow{t.s.Replay}
	}
	t.s.reads.Add(1)
	return t.Tx.QueryRow(ctx, sql, args...)
}

func (t standbyTx) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	t.s.reads.Add(1)
	return t.Tx.Query(ctx, sql, args...)
}

type statusRow struct{ replay time.Time }

func (r statusRow) Scan(dest ...any) error {
	*dest[0].(*bool) = true
	*dest[1].(**time.Time) = &r.replay
	return nil
}
