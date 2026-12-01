// Package app là use case của sổ song phương MKG ↔ HTX ở LÕI CHUNG (pf/apiclient — NDC-MKG-VALVE-BILATERAL #330, báo cáo
// #324 D-30; W5.6 — ADR-0034, kiến trúc v4.1 §38.2):
//
//   - Ledger cài đặt apiclient/port.BilateralLedger cho cổng tích hợp (bên a — MKG): ghi collection_schedule,
//     roll_count_statement đã qua hợp đồng vào cặp đang hiệu lực, đọc cặp/bản ghi cho feed của cặp và tổng kiểm ngày.
//     Mọi giao dịch ở tenant đối tác (app.tenant_id = counterparty, không app.node_id) — chỉ nhánh counterparty của
//     chính sách hai bên.
//   - HTX cài đặt apiclient/port.BilateralHTX cho hệ HTX (bên b): hệ HTX đã kiểm vai coop_manager, Nút HTX có hồ sơ và
//     hợp đồng phục vụ được; ở đây lập / chấm dứt cặp, đọc bản ghi của cặp và ghi xác nhận / phản đối số cuộn
//     (htx_roll_confirmation). Giao dịch ở tenant chủ, app.node_id = Nút HTX — cán bộ cấp trên cùng tenant không thấy.
//   - Collection (collection.go) cài collection_volume và nguồn ô thô của feed (D-01).
//
// Chỉ ghi thêm (RB-1): chấm dứt, xác nhận, phản đối, sửa đều là bản ghi mới.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/contracts/integration"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/apiclient/bilateral/store"
	apiclientport "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/apiclient/port"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/clock"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/ids"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/ledger"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/problem"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/tenant"
)

// Tên hợp đồng song phương (contracts/integration/ingest).
const (
	ContractSchedule     = "collection_schedule"
	ContractStatement    = "roll_count_statement"
	ContractConfirmation = "htx_roll_confirmation"
)

// MaxPageLimit là số bản ghi tối đa mỗi trang đọc.
const MaxPageLimit = 1000

// Ledger cài đặt apiclientport.BilateralLedger (bên a qua cổng tích hợp).
type Ledger struct {
	DB    tenant.Beginner // đã bọc vai r_apiclient
	Clock clock.Clock
}

var _ apiclientport.BilateralLedger = Ledger{}

func (l Ledger) tx(ctx context.Context, tid uuid.UUID, fn func(pgx.Tx) error) error {
	if l.DB == nil {
		return apiclientport.ErrBilateralUnavailable
	}
	return tenant.WithTenantTx(ctx, l.DB, tid, fn)
}

// prepared là bản ghi đã kiểm hợp đồng + chuẩn hóa.
type prepared struct {
	contract    *integration.Contract
	payload     []byte
	sha         string
	entityKey   string
	businessKey string
	htx         uuid.UUID
}

// prepare kiểm bản ghi theo hợp đồng song phương (mặc định từ chối) và phía tác giả side.
func prepare(contract string, version int, raw []byte, side string) (prepared, error) {
	c, err := integration.Get(contract, version)
	if err != nil || c.Kind != integration.KindIngest || c.Bilateral == nil {
		return prepared{}, apiclientport.ErrPairMissing.WithDetail("Hợp đồng " + contract + " không phải hợp đồng song phương")
	}
	if c.Bilateral.AuthorSide != side {
		return prepared{}, apiclientport.ErrBilateralWrongSide.WithDetail("Hợp đồng " + c.ID() + " do bên " + c.Bilateral.AuthorSide + " ghi")
	}
	if err := c.ValidateRecord(raw); err != nil {
		return prepared{}, apiclientport.ErrBilateralRecordInvalid.WithDetail(trim(err.Error()))
	}
	payload, err := integration.CanonicalJSON(raw)
	if err != nil {
		return prepared{}, apiclientport.ErrBilateralRecordInvalid
	}
	p := prepared{contract: c, payload: payload}
	if p.sha, err = integration.PayloadSHA256(payload); err != nil {
		return prepared{}, apiclientport.ErrBilateralRecordInvalid
	}
	if p.entityKey, err = c.EntityKeyOf(payload); err != nil {
		return prepared{}, apiclientport.ErrBilateralRecordInvalid.WithDetail(err.Error())
	}
	if p.businessKey, err = c.BusinessKeyOf(payload); err != nil {
		return prepared{}, apiclientport.ErrBilateralRecordInvalid.WithDetail(err.Error())
	}
	key, err := c.PairKeyOf(payload)
	if err != nil {
		return prepared{}, apiclientport.ErrBilateralRecordInvalid.WithDetail(err.Error())
	}
	if p.htx, err = uuid.Parse(key); err != nil {
		return prepared{}, apiclientport.ErrBilateralRecordInvalid.WithField("htx_ref", "phải là UUID")
	}
	return p, nil
}

func trim(s string) string {
	if r := []rune(s); len(r) > 300 {
		return string(r[:300])
	}
	return s
}

// AppendCounterparty cài đặt BilateralLedger.
func (l Ledger) AppendCounterparty(ctx context.Context, counterparty uuid.UUID, s apiclientport.BilateralSubmission) error {
	p, err := prepare(s.Contract, s.ContractVersion, s.Payload, apiclientport.SideA)
	if err != nil {
		return err
	}
	if s.HTXRef != uuid.Nil && s.HTXRef != p.htx {
		return apiclientport.ErrBilateralRecordInvalid.WithField("htx_ref", "khác khóa cặp đã tách ở cổng")
	}
	if s.Channel != apiclientport.ChannelAPI && s.Channel != apiclientport.ChannelFile {
		s.Channel = apiclientport.ChannelAPI
	}
	pairID := apiclientport.PairID(counterparty, p.htx)
	at := s.ReceivedAt
	if at.IsZero() {
		at = l.Clock.Now()
	}
	var pair *store.Pair
	err = l.tx(ctx, counterparty, func(tx pgx.Tx) error {
		var err error
		if pair, err = store.PairByID(ctx, tx, pairID); err != nil {
			return err
		}
		if pair == nil || !pair.Active() || pair.Counterparty != counterparty {
			return apiclientport.ErrPairMissing
		}
		idx := s.Index
		cid, bid := s.ClientID, s.BatchID
		return store.InsertRecord(ctx, tx, store.Record{ID: ids.New(), TenantID: pair.TenantID, PairID: pairID, HTXNodeID: pair.HTXNodeID,
			Counterparty: counterparty, Contract: p.contract.Name, ContractVersion: p.contract.Version, RecordRef: p.entityKey,
			BusinessKey: p.businessKey, Payload: p.payload, PayloadSHA256: p.sha, AuthorSide: apiclientport.SideA, Channel: s.Channel,
			ClientID: &cid, BatchID: &bid, ItemIndex: &idx, EventTime: at, ActorRef: s.ClientID})
	})
	if !errors.Is(err, ledger.ErrDuplicate) {
		return err
	}
	return l.sameContent(ctx, counterparty, pairID, p)
}

// sameContent: khóa nghiệp vụ đã ghi — cùng nội dung → nil (gọi lặp), khác → 409.
func (l Ledger) sameContent(ctx context.Context, tid, pairID uuid.UUID, p prepared) error {
	var prev string
	if err := l.tx(ctx, tid, func(tx pgx.Tx) error {
		var err error
		prev, err = store.RecordHash(ctx, tx, pairID, p.contract.Name, p.contract.Version, p.businessKey)
		return err
	}); err != nil {
		return err
	}
	if prev != p.sha {
		return apiclientport.ErrBilateralKeyConflict
	}
	return nil
}

func toPair(p store.Pair) apiclientport.BilateralPair {
	out := apiclientport.BilateralPair{PairID: p.PairID, OwnerTenant: p.TenantID, HTXRef: p.HTXNodeID, Counterparty: p.Counterparty, Active: p.Active()}
	if out.Active {
		out.Since = p.LastAt
	} else {
		at := p.LastAt
		out.TerminatedAt = &at
	}
	return out
}

// CounterpartyPair cài đặt BilateralLedger.
func (l Ledger) CounterpartyPair(ctx context.Context, counterparty, htxRef uuid.UUID) (apiclientport.BilateralPair, error) {
	var pair *store.Pair
	err := l.tx(ctx, counterparty, func(tx pgx.Tx) error {
		var err error
		pair, err = store.PairByID(ctx, tx, apiclientport.PairID(counterparty, htxRef))
		return err
	})
	if err != nil {
		return apiclientport.BilateralPair{}, err
	}
	if pair == nil || pair.Counterparty != counterparty || pair.HTXNodeID != htxRef {
		return apiclientport.BilateralPair{}, apiclientport.ErrPairMissing
	}
	return toPair(*pair), nil
}

// CounterpartyPairs cài đặt BilateralLedger.
func (l Ledger) CounterpartyPairs(ctx context.Context, counterparty uuid.UUID) ([]apiclientport.BilateralPair, error) {
	var ps []store.Pair
	err := l.tx(ctx, counterparty, func(tx pgx.Tx) error {
		var err error
		ps, err = store.PairsByCounterparty(ctx, tx, counterparty)
		return err
	})
	out := make([]apiclientport.BilateralPair, 0, len(ps))
	for _, p := range ps {
		out = append(out, toPair(p))
	}
	return out, err
}

func toRecord(r store.Record) apiclientport.BilateralRecord {
	return apiclientport.BilateralRecord{ID: r.ID, PairID: r.PairID, HTXRef: r.HTXNodeID, Seq: r.Seq, Contract: r.Contract,
		ContractVersion: r.ContractVersion, EntityKey: r.RecordRef, BusinessKey: r.BusinessKey, AuthorSide: r.AuthorSide, Channel: r.Channel,
		Payload: json.RawMessage(r.Payload), PayloadSHA256: r.PayloadSHA256, RecordedAt: r.RecordedAt}
}

func toRecords(rs []store.Record) []apiclientport.BilateralRecord {
	out := make([]apiclientport.BilateralRecord, 0, len(rs))
	for _, r := range rs {
		out = append(out, toRecord(r))
	}
	return out
}

// PairRecords cài đặt BilateralLedger.
func (l Ledger) PairRecords(ctx context.Context, counterparty, pairID uuid.UUID, afterSeq int64, limit int) ([]apiclientport.BilateralRecord, error) {
	if limit <= 0 || limit > MaxPageLimit {
		limit = MaxPageLimit
	}
	var rs []store.Record
	err := l.tx(ctx, counterparty, func(tx pgx.Tx) error {
		var err error
		rs, err = store.RecordsAfter(ctx, tx, pairID, afterSeq, limit)
		return err
	})
	return toRecords(rs), err
}

// DayRecords cài đặt BilateralLedger.
func (l Ledger) DayRecords(ctx context.Context, counterparty uuid.UUID, contract string, pairID uuid.UUID, from, to time.Time) ([]apiclientport.BilateralRecord, error) {
	var rs []store.Record
	err := l.tx(ctx, counterparty, func(tx pgx.Tx) error {
		var err error
		rs, err = store.CounterpartyDayRecords(ctx, tx, counterparty, contract, pairID, from, to)
		return err
	})
	return toRecords(rs), err
}

// ---------------------------------------------------------------------------
// Phía HTX (bên b) — hệ HTX gọi sau khi tự kiểm vai, Nút và hợp đồng
// ---------------------------------------------------------------------------

// HTX cài đặt apiclientport.BilateralHTX.
type HTX struct {
	DB    tenant.Beginner // đã bọc vai r_apiclient
	Clock clock.Clock
}

var _ apiclientport.BilateralHTX = HTX{}

// tx mở giao dịch ở tenant chủ với app.node_id = Nút HTX (nhánh HTX của chính sách hai bên).
func (s HTX) tx(ctx context.Context, h apiclientport.HTXParty, fn func(pgx.Tx) error) error {
	if s.DB == nil {
		return apiclientport.ErrBilateralUnavailable
	}
	if h.Tenant == uuid.Nil || h.Node == uuid.Nil {
		return tenant.ErrMissing
	}
	return tenant.WithTenantTx(ctx, s.DB, h.Tenant, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT set_config('app.node_id', $1::text, true)`, h.Node.String()); err != nil {
			return err
		}
		return fn(tx)
	})
}

// HTXPairs cài đặt BilateralHTX.
func (s HTX) HTXPairs(ctx context.Context, h apiclientport.HTXParty) ([]apiclientport.BilateralPair, error) {
	var ps []store.Pair
	err := s.tx(ctx, h, func(tx pgx.Tx) error {
		var err error
		ps, err = store.PairsByHTX(ctx, tx, h.Tenant, h.Node)
		return err
	})
	out := make([]apiclientport.BilateralPair, 0, len(ps))
	for _, x := range ps {
		out = append(out, toPair(x))
	}
	return out, err
}

// pairEvent ghi một sự kiện vòng đời cặp sau khi kiểm trạng thái hiện tại; idem_key 'pair:<id>:<n>' chặn hai lần ghi
// đồng thời trên cùng trạng thái.
func (s HTX) pairEvent(ctx context.Context, h apiclientport.HTXParty, counterparty uuid.UUID, action string, reason *string) (apiclientport.BilateralPair, error) {
	pairID := apiclientport.PairID(counterparty, h.Node)
	now := s.Clock.Now()
	var out store.Pair
	err := s.tx(ctx, h, func(tx pgx.Tx) error {
		cur, err := store.PairByID(ctx, tx, pairID)
		if err != nil {
			return err
		}
		var n int64
		if cur != nil {
			n = cur.Events
		}
		switch {
		case action == "established" && cur != nil && cur.Active():
			return apiclientport.ErrBilateralPairState.WithDetail("Cặp đang hiệu lực")
		case action == "terminated" && (cur == nil || !cur.Active()):
			return apiclientport.ErrPairMissing
		}
		e := store.PairEvent{ID: ids.New(), TenantID: h.Tenant, PairID: pairID, HTXNodeID: h.Node, Counterparty: counterparty,
			AuthorSide: apiclientport.SideB, Action: action, Reason: reason, EventTime: now, ActorRef: h.Actor,
			IdemKey: "pair:" + pairID.String() + ":" + itoa64(n+1)}
		if err := store.InsertPairEvent(ctx, tx, e); err != nil {
			return err
		}
		out = store.Pair{PairID: pairID, TenantID: h.Tenant, HTXNodeID: h.Node, Counterparty: counterparty, LastAction: action, LastAt: now, Events: n + 1}
		return nil
	})
	if errors.Is(err, ledger.ErrDuplicate) {
		return apiclientport.BilateralPair{}, apiclientport.ErrBilateralPairState.WithDetail("Cặp vừa được thao tác đồng thời — tải lại")
	}
	return toPair(out), err
}

func itoa64(n int64) string { return strconv.FormatInt(n, 10) }

// EstablishPair cài đặt BilateralHTX.
func (s HTX) EstablishPair(ctx context.Context, h apiclientport.HTXParty, counterparty uuid.UUID) (apiclientport.BilateralPair, error) {
	if counterparty == uuid.Nil || counterparty == h.Tenant {
		return apiclientport.BilateralPair{}, problem.Validation.WithField("counterparty_tenant_id", "tenant đối tác khác tenant của HTX")
	}
	return s.pairEvent(ctx, h, counterparty, "established", nil)
}

// TerminatePair cài đặt BilateralHTX. Bản ghi cũ giữ nguyên (chỉ ghi thêm); bên đối tác bị từ chối ghi và đọc feed cặp
// từ lời gọi kế tiếp.
func (s HTX) TerminatePair(ctx context.Context, h apiclientport.HTXParty, pairID uuid.UUID, reason string) (apiclientport.BilateralPair, error) {
	reason = strings.TrimSpace(reason)
	if n := len([]rune(reason)); n < 10 || n > 500 {
		return apiclientport.BilateralPair{}, problem.Validation.WithField("reason", "10–500 ký tự")
	}
	var cur *store.Pair
	if err := s.tx(ctx, h, func(tx pgx.Tx) error {
		var err error
		cur, err = store.PairByID(ctx, tx, pairID)
		return err
	}); err != nil {
		return apiclientport.BilateralPair{}, err
	}
	if cur == nil || cur.HTXNodeID != h.Node || cur.TenantID != h.Tenant {
		return apiclientport.BilateralPair{}, apiclientport.ErrPairMissing
	}
	return s.pairEvent(ctx, h, cur.Counterparty, "terminated", &reason)
}

// HTXRecords cài đặt BilateralHTX.
func (s HTX) HTXRecords(ctx context.Context, h apiclientport.HTXParty, pairID uuid.UUID, after int64, limit int) ([]apiclientport.BilateralRecord, error) {
	if limit <= 0 || limit > MaxPageLimit {
		limit = 100
	}
	var rs []store.Record
	err := s.tx(ctx, h, func(tx pgx.Tx) error {
		cur, err := store.PairByID(ctx, tx, pairID)
		if err != nil {
			return err
		}
		if cur == nil || cur.HTXNodeID != h.Node {
			return apiclientport.ErrPairMissing
		}
		rs, err = store.RecordsAfter(ctx, tx, pairID, after, limit)
		return err
	})
	return toRecords(rs), err
}

// statementView là các trường của roll_count_statement mà xác nhận đối chiếu.
type statementView struct {
	Rolls int64 `json:"rolls"`
}

type confirmationView struct {
	StatementRef      string  `json:"statement_ref"`
	StatementRevision int64   `json:"statement_revision"`
	MKGRolls          int64   `json:"mkg_rolls"`
	Outcome           string  `json:"outcome"`
	HTXRolls          *int64  `json:"htx_rolls"`
	Reason            *string `json:"reason"`
}

// Confirm cài đặt BilateralHTX: bản ghi đúng hợp đồng htx_roll_confirmation v1, htx_ref = Nút HTX, phản hồi đúng một
// revision bảng kê đã có trong cặp (mkg_rolls khớp), phản đối phải có htx_rolls + lý do; cặp phải đang hiệu lực.
func (s HTX) Confirm(ctx context.Context, h apiclientport.HTXParty, raw []byte) (apiclientport.BilateralRecord, bool, error) {
	pr, err := prepare(ContractConfirmation, 1, raw, apiclientport.SideB)
	if err != nil {
		return apiclientport.BilateralRecord{}, false, err
	}
	if pr.htx != h.Node {
		return apiclientport.BilateralRecord{}, false, apiclientport.ErrBilateralRecordInvalid.WithField("htx_ref", "phải là HTX của người gọi")
	}
	var cv confirmationView
	if err := json.Unmarshal(pr.payload, &cv); err != nil {
		return apiclientport.BilateralRecord{}, false, apiclientport.ErrBilateralRecordInvalid
	}
	if cv.Outcome == "disputed" && (cv.HTXRolls == nil || cv.Reason == nil || strings.TrimSpace(*cv.Reason) == "") {
		return apiclientport.BilateralRecord{}, false, problem.Validation.WithField("htx_rolls", "phản đối phải có htx_rolls và reason")
	}
	now := s.Clock.Now()
	var (
		out     store.Record
		created bool
	)
	err = s.tx(ctx, h, func(tx pgx.Tx) error {
		st, err := store.RecordByKey(ctx, tx, ContractStatement, cv.StatementRef+integration.EntityKeySep+itoa64(cv.StatementRevision))
		if err != nil {
			return err
		}
		if st == nil || st.HTXNodeID != h.Node {
			return apiclientport.ErrBilateralStatementUnknown
		}
		var sv statementView
		if err := json.Unmarshal(st.Payload, &sv); err != nil {
			return err
		}
		if sv.Rolls != cv.MKGRolls {
			return apiclientport.ErrBilateralRollsMismatch
		}
		pair, err := store.PairByID(ctx, tx, st.PairID)
		if err != nil {
			return err
		}
		if pair == nil || !pair.Active() {
			return apiclientport.ErrPairMissing
		}
		out = store.Record{ID: ids.New(), TenantID: h.Tenant, PairID: pair.PairID, HTXNodeID: h.Node, Counterparty: pair.Counterparty,
			Contract: pr.contract.Name, ContractVersion: pr.contract.Version, RecordRef: pr.entityKey, BusinessKey: pr.businessKey,
			Payload: pr.payload, PayloadSHA256: pr.sha, AuthorSide: apiclientport.SideB, Channel: apiclientport.ChannelApp, EventTime: now,
			ActorRef: h.Actor}
		created = true
		return store.InsertRecord(ctx, tx, out)
	})
	if errors.Is(err, ledger.ErrDuplicate) {
		created = false
		err = s.tx(ctx, h, func(tx pgx.Tx) error {
			prev, err := store.RecordByKey(ctx, tx, ContractConfirmation, pr.businessKey)
			if err != nil {
				return err
			}
			if prev == nil || prev.PayloadSHA256 != pr.sha {
				return apiclientport.ErrBilateralKeyConflict
			}
			out = *prev
			return nil
		})
	}
	if err != nil {
		return apiclientport.BilateralRecord{}, false, err
	}
	if created {
		// recorded_at do sổ đặt (now() của giao dịch): đọc lại để trả đúng giá trị tổng kiểm dùng.
		if err := s.tx(ctx, h, func(tx pgx.Tx) error {
			prev, err := store.RecordByKey(ctx, tx, ContractConfirmation, pr.businessKey)
			if err == nil && prev != nil {
				out = *prev
			}
			return err
		}); err != nil {
			return apiclientport.BilateralRecord{}, false, err
		}
	}
	return toRecord(out), created, nil
}
