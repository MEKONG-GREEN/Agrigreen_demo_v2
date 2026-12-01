package app

// Thông báo bản ghi song phương mới cho tenant chủ (NDC-MKG-VALVE-BILATERAL-NOTIFY #338). MKG ghi vào sổ trong giao dịch ở
// tenant MKG, còn quản lý HTX ở tenant chủ của cặp. Notifier chạy dưới CHÍNH tenant chủ (app.node_id = Nút HTX, nhánh HTX
// của chính sách hai bên): đọc bản ghi của cặp sau con trỏ, phát một sự kiện vào outbox của tenant chủ cho mỗi lịch gom /
// bảng kê của bên a, rồi nâng con trỏ — cùng một giao dịch, nên không mất bản ghi (con trỏ chỉ tiến khi sự kiện đã ghi)
// và không báo trùng (mỗi seq của cặp phát đúng một lần). Không nới RLS của outbox, không đường ghi chéo tenant.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/apiclient/bilateral/store"
	apiclientport "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/apiclient/port"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/clock"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/ids"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/outbox"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/tenant"
)

// notifyBatch là số bản ghi tối đa mỗi giao dịch của một cặp.
const notifyBatch = 200

// PartyLister trả (tenant chủ, Nút HTX) có cặp.
type PartyLister func(ctx context.Context) ([]apiclientport.HTXParty, error)

// NotifyParties dựng PartyLister từ pool vai ag_ops_jobs (worker, nối thẳng; chỉ hai cột định danh của sổ vòng đời cặp).
func NotifyParties(pool *pgxpool.Pool) PartyLister {
	return func(ctx context.Context) ([]apiclientport.HTXParty, error) {
		ps, err := store.NotifyParties(ctx, pool)
		out := make([]apiclientport.HTXParty, 0, len(ps))
		for _, p := range ps {
			out = append(out, apiclientport.HTXParty{Tenant: p[0], Node: p[1]})
		}
		return out, err
	}
}

// Notifier phát sự kiện bản ghi song phương mới ở tenant chủ (job apiclientport.JobBilateralNotify).
type Notifier struct {
	DB    tenant.Beginner // đã bọc vai r_apiclient
	Clock clock.Clock
}

// Run chạy một lượt cho mọi (tenant chủ, Nút HTX); trả số sự kiện đã phát. Lỗi của một cặp không chặn cặp khác.
func (n Notifier) Run(ctx context.Context, parties PartyLister) (int, error) {
	ps, err := parties(ctx)
	if err != nil {
		return 0, err
	}
	total := 0
	var errs []error
	for _, h := range ps {
		var pairs []store.Pair
		if err := (HTX{DB: n.DB}).tx(ctx, h, func(tx pgx.Tx) error {
			var err error
			pairs, err = store.PairsByHTX(ctx, tx, h.Tenant, h.Node)
			return err
		}); err != nil {
			errs = append(errs, fmt.Errorf("HTX %s: %w", h.Node, err))
			continue
		}
		for _, p := range pairs {
			for {
				k, more, err := n.batch(ctx, h, p.PairID)
				total += k
				if err != nil {
					errs = append(errs, fmt.Errorf("cặp %s: %w", p.PairID, err))
				}
				if err != nil || !more {
					break
				}
			}
		}
	}
	return total, errors.Join(errs...)
}

// batch phát sự kiện cho tối đa notifyBatch bản ghi sau con trỏ của cặp; more = có thể còn bản ghi.
func (n Notifier) batch(ctx context.Context, h apiclientport.HTXParty, pairID uuid.UUID) (int, bool, error) {
	emitted, more := 0, false
	err := (HTX{DB: n.DB}).tx(ctx, h, func(tx pgx.Tx) error {
		emitted = 0
		last, err := store.LockNotifyCursor(ctx, tx, h.Tenant, pairID)
		if err != nil {
			return err
		}
		recs, err := store.RecordsAfter(ctx, tx, pairID, last, notifyBatch)
		if err != nil || len(recs) == 0 {
			return err
		}
		now := n.Clock.Now()
		for _, r := range recs {
			typ, payload, err := notifyPayload(r)
			if err != nil {
				return err
			}
			if typ == "" {
				continue
			}
			if err := outbox.Enqueue(ctx, tx, outbox.Event{ID: ids.New(), TenantID: h.Tenant, Type: typ, SchemaVersion: 1,
				OccurredAt: r.RecordedAt, Producer: apiclientport.Producer, Payload: payload}); err != nil {
				return err
			}
			emitted++
		}
		more = len(recs) == notifyBatch
		return store.SetNotifyCursor(ctx, tx, h.Tenant, pairID, recs[len(recs)-1].Seq, now)
	})
	return emitted, more, err
}

// notifyPayload dựng sự kiện cho bản ghi bên a (lịch gom, bảng kê); bản ghi khác → ("", nil).
func notifyPayload(r store.Record) (string, any, error) {
	if r.AuthorSide != apiclientport.SideA {
		return "", nil, nil
	}
	switch r.Contract {
	case ContractSchedule:
		var p apiclientport.CollectionScheduleReceivedV1
		if err := json.Unmarshal(r.Payload, &p); err != nil {
			return "", nil, err
		}
		p.RecordID, p.PairID, p.HTXRef = r.ID, r.PairID, r.HTXNodeID
		return apiclientport.EventCollectionScheduleReceived, p, nil
	case ContractStatement:
		var p apiclientport.RollCountStatementReceivedV1
		if err := json.Unmarshal(r.Payload, &p); err != nil {
			return "", nil, err
		}
		p.RecordID, p.PairID, p.HTXRef = r.ID, r.PairID, r.HTXNodeID
		return apiclientport.EventRollCountStatementReceived, p, nil
	}
	return "", nil, nil
}
