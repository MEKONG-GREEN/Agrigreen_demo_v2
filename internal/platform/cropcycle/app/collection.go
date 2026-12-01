package app

// Lịch sử van thu gom rơm MKG ↔ HTX (G3-2, pf 000040) — CHỈ ĐỌC từ NDC-MKG-VALVE-BILATERAL (#330, báo cáo #324 D-21,
// D-30): lịch gom, bảng kê và phản hồi đi một đường qua sổ song phương ở lõi (pf/apiclient, /v1/bilateral/* phía HTX,
// cổng tích hợp phía MKG). Consumer van đã gỡ, bảng collection_* thu quyền ghi (pf 20261201030003). Còn lại:
//
//   - đọc lịch gom / bảng kê / phản hồi đã nhận (quản lý HTX của đúng HTX, quản trị; cán bộ KN chỉ lịch gom theo xã);
//   - ghi phản hồi mới (HTTP và chiều lên đồng bộ htx_collection_response), luồng phản hồi cho MKG
//     /v1/partner/htx-collection/responses: 410 cropcycle.valve_closed.

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/cropcycle/port"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/cropcycle/store"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/authz"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/problem"
)

// Mã lỗi thu gom (docs/errors.md, mục pf/cropcycle).
var (
	ErrStatementNotFound = problem.New(http.StatusNotFound, "cropcycle.collection_statement_not_found", "Không tìm thấy bảng kê thu gom")
	// ErrValveClosed: van thu gom thôi nhận ghi (#330) — phản hồi của HTX ghi qua /v1/bilateral/confirmations, MKG đọc
	// qua feed của cặp GET /v1/feeds/bilateral trên cổng tích hợp.
	ErrValveClosed = problem.New(http.StatusGone, "cropcycle.valve_closed",
		"Van thu gom đã đóng — lịch gom, bảng kê và phản hồi đi qua sổ song phương (/v1/bilateral/*, /v1/feeds/bilateral)")
)

// ---------------------------------------------------------------------------
// Đọc (Application API)
// ---------------------------------------------------------------------------

// collectionFilter: quản lý HTX = HTX của mình; quản trị = toàn tenant (hoặc một HTX);
// cán bộ KN = xã trong phạm vi (chỉ lịch gom, units = true).
func (a access) collectionFilter(coop uuid.UUID, units bool) store.CollectionFilter {
	switch a.kind {
	case accAll:
		if coop != uuid.Nil {
			return store.CollectionFilter{Coop: coop}
		}
		return store.CollectionFilter{All: true}
	case accCoop:
		if a.p.OrgRef == uuid.Nil || (coop != uuid.Nil && coop != a.p.OrgRef) {
			return store.CollectionFilter{Units: []string{}}
		}
		return store.CollectionFilter{Coop: a.p.OrgRef}
	case accKN:
		if !units {
			return store.CollectionFilter{Units: []string{}}
		}
		if a.sc.All {
			if coop != uuid.Nil {
				return store.CollectionFilter{Coop: coop}
			}
			return store.CollectionFilter{All: true}
		}
		return store.CollectionFilter{Units: a.sc.Units}
	}
	return store.CollectionFilter{Units: []string{}}
}

// CollectionListInput là bộ lọc danh sách lịch gom / bảng kê.
type CollectionListInput struct {
	CooperativeRef uuid.UUID // quản trị / KN toàn quốc lọc theo HTX; quản lý HTX luôn là HTX của mình
	Status         string
	After          uuid.UUID
	Limit          int
}

var scheduleStatuses = map[string]bool{"": true, "planned": true, "confirmed": true, "in_progress": true, "completed": true, "cancelled": true}

// ListCollectionSchedules liệt kê lịch gom MKG (quản lý HTX, quản trị, cán bộ KN theo xã).
func (s *Service) ListCollectionSchedules(ctx context.Context, in CollectionListInput) (Page[store.ScheduleView], error) {
	a, err := s.access(ctx, append([]string{port.RoleCoopManager, authz.RolePlatformAdmin}, knRoles...)...)
	if err != nil {
		return Page[store.ScheduleView]{}, err
	}
	if !scheduleStatuses[in.Status] {
		return Page[store.ScheduleView]{}, problem.Validation.WithField("status", "planned | confirmed | in_progress | completed | cancelled")
	}
	limit := clampLimit(in.Limit)
	f := a.collectionFilter(in.CooperativeRef, true)
	var items []store.ScheduleView
	err = s.inTx(ctx, a.p.TenantID, func(tx pgx.Tx) error {
		var e error
		items, e = store.ListSchedules(ctx, tx, f, in.Status, in.After, limit+1)
		return e
	})
	if err != nil {
		return Page[store.ScheduleView]{}, err
	}
	pg := Page[store.ScheduleView]{Items: items}
	if len(items) > limit {
		pg.Items = items[:limit]
		last := items[limit-1].ScheduleRef
		pg.Next = &last
	}
	return pg, nil
}

// StatementItem là bảng kê đã nhận. PlotCode luôn rỗng từ #330 (mã thửa thuộc hệ HTX; van chỉ còn lịch sử).
type StatementItem struct {
	store.StatementView
	PlotCode string
}

// ListCollectionStatements liệt kê bảng kê số cuộn (quản lý HTX của mình, quản trị).
// status: pending | confirmed | disputed | "".
func (s *Service) ListCollectionStatements(ctx context.Context, in CollectionListInput) (Page[StatementItem], error) {
	a, err := s.access(ctx, port.RoleCoopManager, authz.RolePlatformAdmin)
	if err != nil {
		return Page[StatementItem]{}, err
	}
	switch in.Status {
	case "", store.StatementPending, store.StatementConfirmed, store.StatementDisputed:
	default:
		return Page[StatementItem]{}, problem.Validation.WithField("status", "pending | confirmed | disputed")
	}
	limit := clampLimit(in.Limit)
	f := a.collectionFilter(in.CooperativeRef, false)
	var rows []store.StatementView
	err = s.inTx(ctx, a.p.TenantID, func(tx pgx.Tx) error {
		var e error
		rows, e = store.ListStatements(ctx, tx, f, in.Status, in.After, limit+1)
		return e
	})
	if err != nil {
		return Page[StatementItem]{}, err
	}
	pg := Page[StatementItem]{}
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[limit-1].StatementRef
		pg.Next = &last
	}
	pg.Items = make([]StatementItem, 0, len(rows))
	for _, r := range rows {
		pg.Items = append(pg.Items, StatementItem{StatementView: r})
	}
	return pg, nil
}

// StatementDetail là bảng kê kèm lịch sử phản hồi.
type StatementDetail struct {
	Statement StatementItem
	Responses []store.Response
}

// GetCollectionStatement đọc một bảng kê và các phản hồi (quản lý HTX của mình, quản trị).
func (s *Service) GetCollectionStatement(ctx context.Context, ref uuid.UUID) (StatementDetail, error) {
	a, err := s.access(ctx, port.RoleCoopManager, authz.RolePlatformAdmin)
	if err != nil {
		return StatementDetail{}, err
	}
	var d StatementDetail
	var st *store.StatementView
	err = s.inTx(ctx, a.p.TenantID, func(tx pgx.Tx) error {
		var e error
		if st, e = store.StatementByRef(ctx, tx, ref, false); e != nil || st == nil {
			return e
		}
		d.Responses, e = store.ResponsesOfStatement(ctx, tx, ref)
		return e
	})
	if err != nil {
		return d, err
	}
	if st == nil || !a.sees("", st.CooperativeRef) {
		return d, ErrStatementNotFound
	}
	d.Statement = StatementItem{StatementView: *st}
	return d, nil
}
