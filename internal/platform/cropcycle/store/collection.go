package store

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ---------------------------------------------------------------------------
// Bảng chiếu lịch gom
// ---------------------------------------------------------------------------

// ScheduleView là một dòng collection_schedule_view.
type ScheduleView struct {
	ScheduleRef    uuid.UUID
	CooperativeRef uuid.UUID
	CommuneCode    string
	WindowFrom     time.Time
	WindowTo       time.Time
	Status         string
	Revision       int
	ReceiptID      uuid.UUID
	SourceTenantID uuid.UUID
	PublishedAt    time.Time
	ReceivedAt     time.Time
	SyncSeq        int64
	UpdatedAt      time.Time
}

const scheduleCols = `schedule_ref, cooperative_ref, commune_code, window_from, window_to, status, revision, receipt_id,
  source_tenant_id, published_at, received_at, sync_seq, updated_at`

func scanSchedule(row pgx.Row) (ScheduleView, error) {
	var v ScheduleView
	err := row.Scan(&v.ScheduleRef, &v.CooperativeRef, &v.CommuneCode, &v.WindowFrom, &v.WindowTo, &v.Status, &v.Revision,
		&v.ReceiptID, &v.SourceTenantID, &v.PublishedAt, &v.ReceivedAt, &v.SyncSeq, &v.UpdatedAt)
	return v, err
}

// CollectionFilter là phạm vi đọc lịch gom / bảng kê: Coop ≠ Nil = một HTX; Units ≠ nil
// = các xã (cán bộ KN, chỉ lịch gom); cả hai rỗng + All = toàn tenant.
type CollectionFilter struct {
	All   bool
	Coop  uuid.UUID
	Units []string
}

func (f CollectionFilter) args() (bool, uuid.UUID, bool, []string) {
	return f.All, f.Coop, f.Units != nil, strs(f.Units)
}

// ListSchedules liệt kê lịch gom mới nhất trước (schedule_ref UUIDv7 giảm dần).
func ListSchedules(ctx context.Context, tx pgx.Tx, f CollectionFilter, status string, after uuid.UUID, limit int) ([]ScheduleView, error) {
	all, coop, byUnits, units := f.args()
	rows, err := tx.Query(ctx, "SELECT "+scheduleCols+` FROM pf_cropcycle.collection_schedule_view
	    WHERE ($1::boolean OR cooperative_ref = $2::uuid OR ($3::boolean AND commune_code = ANY($4::text[])))
	      AND ($5::text = '' OR status = $5::text)
	      AND ($6::uuid = '00000000-0000-0000-0000-000000000000'::uuid OR schedule_ref < $6::uuid)
	    ORDER BY schedule_ref DESC LIMIT $7::int`, all, coop, byUnits, units, status, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ScheduleView{}
	for rows.Next() {
		v, err := scanSchedule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// SchedulesChangedAfter trả lịch gom của một HTX đổi sau con trỏ đồng bộ.
func SchedulesChangedAfter(ctx context.Context, tx pgx.Tx, coop uuid.UUID, all bool, after int64, limit int) ([]ScheduleView, error) {
	rows, err := tx.Query(ctx, "SELECT "+scheduleCols+` FROM pf_cropcycle.collection_schedule_view
	    WHERE ($1::boolean OR cooperative_ref = $2::uuid) AND sync_seq > $3::bigint ORDER BY sync_seq LIMIT $4::int`, all, coop, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ScheduleView{}
	for rows.Next() {
		v, err := scanSchedule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// ---------------------------------------------------------------------------
// Bảng chiếu bảng kê
// ---------------------------------------------------------------------------

// StatementView là một dòng collection_statement_view.
type StatementView struct {
	StatementRef     uuid.UUID
	CooperativeRef   uuid.UUID
	PlotRef          uuid.UUID
	SeasonRef        *uuid.UUID
	CollectedOn      time.Time
	Rolls            int
	Revision         int
	ReceiptID        uuid.UUID
	SourceTenantID   uuid.UUID
	PublishedAt      time.Time
	ReceivedAt       time.Time
	ResponseID       *uuid.UUID
	ResponseRevision *int
	ResponseOutcome  *string
	ResponseHTXRolls *int
	ResponseReason   *string
	RespondedAt      *time.Time
	SyncSeq          int64
	UpdatedAt        time.Time
}

// Pending cho biết HTX chưa phản hồi revision hiện hành.
func (v StatementView) Pending() bool {
	return v.ResponseRevision == nil || *v.ResponseRevision != v.Revision
}

const statementCols = `statement_ref, cooperative_ref, plot_ref, season_ref, collected_on, rolls, revision, receipt_id,
  source_tenant_id, published_at, received_at, response_id, response_revision, response_outcome, response_htx_rolls,
  response_reason, responded_at, sync_seq, updated_at`

func scanStatement(row pgx.Row) (StatementView, error) {
	var v StatementView
	err := row.Scan(&v.StatementRef, &v.CooperativeRef, &v.PlotRef, &v.SeasonRef, &v.CollectedOn, &v.Rolls, &v.Revision,
		&v.ReceiptID, &v.SourceTenantID, &v.PublishedAt, &v.ReceivedAt, &v.ResponseID, &v.ResponseRevision, &v.ResponseOutcome,
		&v.ResponseHTXRolls, &v.ResponseReason, &v.RespondedAt, &v.SyncSeq, &v.UpdatedAt)
	return v, err
}

// StatementByRef đọc bảng kê; lock = FOR UPDATE. nil nếu chưa có.
func StatementByRef(ctx context.Context, tx pgx.Tx, ref uuid.UUID, lock bool) (*StatementView, error) {
	q := "SELECT " + statementCols + " FROM pf_cropcycle.collection_statement_view WHERE statement_ref = $1::uuid"
	if lock {
		q += " FOR UPDATE"
	}
	v, err := scanStatement(tx.QueryRow(ctx, q, ref))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &v, nil
}

// Trạng thái lọc bảng kê.
const (
	StatementPending   = "pending"
	StatementConfirmed = "confirmed"
	StatementDisputed  = "disputed"
)

// ListStatements liệt kê bảng kê mới nhất trước. status: pending (chưa phản hồi revision
// hiện hành) | confirmed | disputed (phản hồi cho revision hiện hành) | "" (mọi).
func ListStatements(ctx context.Context, tx pgx.Tx, f CollectionFilter, status string, after uuid.UUID, limit int) ([]StatementView, error) {
	rows, err := tx.Query(ctx, "SELECT "+statementCols+` FROM pf_cropcycle.collection_statement_view
	    WHERE ($1::boolean OR cooperative_ref = $2::uuid)
	      AND ($3::text = ''
	        OR ($3::text = 'pending' AND (response_revision IS NULL OR response_revision <> revision))
	        OR (response_revision = revision AND response_outcome = $3::text))
	      AND ($4::uuid = '00000000-0000-0000-0000-000000000000'::uuid OR statement_ref < $4::uuid)
	    ORDER BY statement_ref DESC LIMIT $5::int`, f.All, f.Coop, status, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StatementView{}
	for rows.Next() {
		v, err := scanStatement(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// StatementsChangedAfter trả bảng kê của một HTX đổi sau con trỏ đồng bộ.
func StatementsChangedAfter(ctx context.Context, tx pgx.Tx, coop uuid.UUID, all bool, after int64, limit int) ([]StatementView, error) {
	rows, err := tx.Query(ctx, "SELECT "+statementCols+` FROM pf_cropcycle.collection_statement_view
	    WHERE ($1::boolean OR cooperative_ref = $2::uuid) AND sync_seq > $3::bigint ORDER BY sync_seq LIMIT $4::int`, all, coop, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StatementView{}
	for rows.Next() {
		v, err := scanStatement(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// ---------------------------------------------------------------------------
// Sổ phản hồi của HTX
// ---------------------------------------------------------------------------

// Response là một dòng sổ collection_response.
type Response struct {
	ID                uuid.UUID
	TenantID          uuid.UUID
	Seq               int64
	StatementRef      uuid.UUID
	StatementRevision int
	CooperativeRef    uuid.UUID
	PlotRef           uuid.UUID
	MKGRolls          int
	Outcome           string
	HTXRolls          int
	Reason            *string
	SourceTenantID    uuid.UUID
	FeedSeq           int64
	EventTime         time.Time
	RecordedAt        time.Time
	SupersedesID      *uuid.UUID
	CorrectionReason  *string
	ActorRef          uuid.UUID
	DeviceID          *string
	IdemKey           string
}

const responseCols = `id, tenant_id, seq, statement_ref, statement_revision, cooperative_ref, plot_ref, mkg_rolls, outcome, htx_rolls,
  reason, source_tenant_id, feed_seq, event_time, recorded_at, supersedes_id, correction_reason, actor_ref, device_id, idem_key`

func scanResponse(row pgx.Row) (Response, error) {
	var r Response
	err := row.Scan(&r.ID, &r.TenantID, &r.Seq, &r.StatementRef, &r.StatementRevision, &r.CooperativeRef, &r.PlotRef, &r.MKGRolls,
		&r.Outcome, &r.HTXRolls, &r.Reason, &r.SourceTenantID, &r.FeedSeq, &r.EventTime, &r.RecordedAt, &r.SupersedesID,
		&r.CorrectionReason, &r.ActorRef, &r.DeviceID, &r.IdemKey)
	return r, err
}

func responses(ctx context.Context, tx pgx.Tx, q string, args ...any) ([]Response, error) {
	rows, err := tx.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Response{}
	for rows.Next() {
		r, err := scanResponse(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ResponsesOfStatement liệt kê phản hồi của một bảng kê theo thứ tự ghi.
func ResponsesOfStatement(ctx context.Context, tx pgx.Tx, ref uuid.UUID) ([]Response, error) {
	return responses(ctx, tx, "SELECT "+responseCols+" FROM pf_cropcycle.collection_response WHERE statement_ref = $1::uuid ORDER BY seq", ref)
}
