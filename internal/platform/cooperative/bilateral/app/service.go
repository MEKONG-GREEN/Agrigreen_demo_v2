// Package app là phía HTX (bên b) của luồng song phương MKG ↔ HTX (W5.6 — ADR-0034) trong hệ HTX: người dùng vai
// coop_manager có đơn vị công tác (org_ref) là Nút HTX có hồ sơ lập / chấm dứt cặp với tenant đối tác, xem bản ghi của
// cặp và ghi xác nhận / phản đối số cuộn (htx_roll_confirmation, author_side b). Sổ song phương ở LÕI chung
// (pf/apiclient — NDC-MKG-VALVE-BILATERAL #330, báo cáo #324 D-30): hệ HTX kiểm vai, Nút, hợp đồng rồi gọi cổng lõi
// apiclientport.BilateralHTX — không đọc hay ghi bảng của sổ.
package app

import (
	"context"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/contracts/integration"
	apiclientport "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/apiclient/port"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/cooperative/bilateral/store"
	partyport "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/port"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/authz"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/problem"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/tenant"
)

// ErrNotHTX: người gọi không phải người quản lý HTX của một Nút HTX có hồ sơ (docs/errors.md mục pf/cooperative —
// luồng song phương).
var ErrNotHTX = problem.New(http.StatusForbidden, "cooperative.bilateral_not_htx",
	"Chỉ người quản lý HTX (đơn vị công tác là Nút HTX có hồ sơ) thao tác luồng song phương")

// ContractConfirmation là hợp đồng song phương HTX ghi (contracts/integration/ingest).
const ContractConfirmation = "htx_roll_confirmation"

// MaxPageLimit là số bản ghi tối đa mỗi trang đọc.
const MaxPageLimit = 1000

// Pair là cặp nhìn từ phía HTX.
type Pair = apiclientport.BilateralPair

// Record là bản ghi nhìn từ phía HTX.
type Record = apiclientport.BilateralRecord

// Service là use case phía HTX.
type Service struct {
	DB tenant.Beginner // đã bọc vai r_cooperative — chỉ kiểm hồ sơ HTX
	// Ledger: cổng sổ song phương ở lõi (pf/apiclient). Nil → 503 integration.bilateral_unavailable.
	Ledger apiclientport.BilateralHTX
	// Production: residency.Production — hợp đồng song phương chưa approved KHÔNG BAO GIỜ phục vụ (C-12).
	Production bool
	// AllowProposed: cờ dev/test (AG_BILATERAL_ALLOW_PROPOSED=1) cho hợp đồng proposed ngoài production.
	AllowProposed bool
}

// ErrNotServable: hợp đồng song phương chưa phục vụ ở môi trường này (proposed — bật production chờ C-12).
// Bí danh của định nghĩa duy nhất apiclient/port.ErrContractNotServable (cùng mã cho cổng và App HTX).
var ErrNotServable = apiclientport.ErrContractNotServable

// servable: hợp đồng htx_roll_confirmation v1 phục vụ được (approved không pending; proposed chỉ với cờ ngoài
// production).
func (s *Service) servable() error {
	c, err := integration.Get(ContractConfirmation, 1)
	if err != nil {
		return ErrNotServable
	}
	switch {
	case c.Servable(true):
		return nil
	case !s.Production && s.AllowProposed && c.Servable(false):
		return nil
	}
	return ErrNotServable.WithDetail("Hợp đồng " + c.ID() + " ở trạng thái " + c.Status + " (chờ " + strings.Join(c.Pending, ", ") + ")")
}

// htx kiểm người gọi là người quản lý HTX (vai coop_manager, org_ref là Nút HTX có hồ sơ ở tenant của Principal) và
// trả bên b cho cổng lõi.
func (s *Service) htx(ctx context.Context) (apiclientport.HTXParty, error) {
	p, err := authz.Require(ctx, partyport.RoleCoopManager)
	if err != nil {
		return apiclientport.HTXParty{}, err
	}
	if err := s.servable(); err != nil {
		return apiclientport.HTXParty{}, err
	}
	if s.Ledger == nil {
		return apiclientport.HTXParty{}, apiclientport.ErrBilateralUnavailable
	}
	node := p.OrgRef
	if p.KN != nil {
		node = p.KN.OrgRef
	}
	if node == uuid.Nil || p.TenantID == uuid.Nil {
		return apiclientport.HTXParty{}, ErrNotHTX
	}
	var ok bool
	if err := tenant.WithTenantTx(ctx, s.DB, p.TenantID, func(tx pgx.Tx) error {
		var err error
		ok, err = store.CooperativeExists(ctx, tx, node)
		return err
	}); err != nil {
		return apiclientport.HTXParty{}, err
	}
	if !ok {
		return apiclientport.HTXParty{}, ErrNotHTX
	}
	return apiclientport.HTXParty{Tenant: p.TenantID, Node: node, Actor: p.ActorRef}, nil
}

// Pairs liệt kê cặp của HTX người gọi.
func (s *Service) Pairs(ctx context.Context) ([]Pair, error) {
	h, err := s.htx(ctx)
	if err != nil {
		return nil, err
	}
	return s.Ledger.HTXPairs(ctx, h)
}

// EstablishPair lập cặp song phương giữa HTX người gọi và tenant đối tác counterparty (chỉ bên HTX lập).
func (s *Service) EstablishPair(ctx context.Context, counterparty uuid.UUID) (Pair, error) {
	h, err := s.htx(ctx)
	if err != nil {
		return Pair{}, err
	}
	return s.Ledger.EstablishPair(ctx, h, counterparty)
}

// TerminatePair chấm dứt cặp pairID của HTX người gọi (lý do 10–500 ký tự).
func (s *Service) TerminatePair(ctx context.Context, pairID uuid.UUID, reason string) (Pair, error) {
	h, err := s.htx(ctx)
	if err != nil {
		return Pair{}, err
	}
	return s.Ledger.TerminatePair(ctx, h, pairID, reason)
}

// Records trả tối đa limit bản ghi của cặp pairID (của HTX người gọi) có seq > after.
func (s *Service) Records(ctx context.Context, pairID uuid.UUID, after int64, limit int) ([]Record, error) {
	h, err := s.htx(ctx)
	if err != nil {
		return nil, err
	}
	return s.Ledger.HTXRecords(ctx, h, pairID, after, limit)
}

// Confirm ghi xác nhận / phản đối số cuộn của HTX (htx_roll_confirmation v1, kênh app).
func (s *Service) Confirm(ctx context.Context, raw []byte) (Record, bool, error) {
	h, err := s.htx(ctx)
	if err != nil {
		return Record{}, false, err
	}
	return s.Ledger.Confirm(ctx, h, raw)
}
