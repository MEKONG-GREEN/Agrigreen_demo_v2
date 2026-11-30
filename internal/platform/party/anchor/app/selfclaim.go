package app

// HTX tự nhận quyền neo và ký thỏa thuận chia sẻ cho KN (NDC-HTX-CLAIM-AGREEMENT #318; ADR-0061 mục 2 bước 2, 4, 6,
// phụ lục A, bổ sung 30/11 — HTX nhận quyền bằng cách gọi sổ định danh ở lõi). Người dùng HTX (vai coop_manager, org_ref
// = Nút HTX) gọi thẳng lõi qua App HTX (htx-app) và web /htx:
//
//   - SelfState: neo của Nút người gọi, mẫu thỏa thuận (nhóm 1–2 chọn sẵn, mục nhóm 3 tích riêng) và cấp quyền của Nút.
//   - SelfClaim: nhận quyền theo MST (quy tắc ADR-0052 của claim: một lần mỗi neo, lũy đẳng, 409 cho bên thua). Tài
//     khoản coop_manager đã kích hoạt trên Nút của neo + MST HTX nhập khớp MST neo là chứng cứ xác minh. Ký thỏa thuận →
//     CÙNG giao dịch ghi agreement_ref vào dòng sổ claimed + bảng chiếu neo và tạo share_grant htx_profile cho bên nhận
//     (Agreements, pf/party app). Bên nhận cấu hình theo bên lập neo (AgreementParties — gốc lắp ráp đặt App KN cho neo
//     do KN lập); bên lập neo là bên yêu cầu chia sẻ (đề xuất), HTX ký là người duyệt (R-56). Bên lập không có cấu hình
//     (vd MKG) → không có thỏa thuận.
//   - SelfRevoke: HTX thu hồi cấp quyền của chính Nút mình → lần đọc kế tiếp của KN chỉ còn nhóm 0.

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/anchor/domain"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/anchor/store"
	partyport "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/port"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/authz"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/clock"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/ids"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/problem"
)

// Mã lỗi của thỏa thuận chia sẻ khi HTX tự nhận quyền (docs/errors/pf-cooperative.md).
var (
	ErrAgreementNotOffered = problem.New(http.StatusUnprocessableEntity, "cooperative.htx_anchor_agreement_not_offered",
		"Bên lập neo không có thỏa thuận chia sẻ — nhận quyền không ký")
	ErrAgreementUnavailable = problem.New(http.StatusServiceUnavailable, "cooperative.htx_anchor_agreement_unavailable",
		"Chưa cấu hình tenant bên nhận thỏa thuận chia sẻ — thử lại sau hoặc nhận quyền không ký")
)

// AgreementParty là bên nhận thỏa thuận chia sẻ khi HTX nhận quyền neo do bên đó lập — cấu hình của gốc lắp ráp theo bên
// lập (created_by_kind), lõi không rẽ nhánh theo mã ứng dụng.
type AgreementParty struct {
	Tenant      uuid.UUID // tenant bên nhận; uuid.Nil = chưa cấu hình → ký trả ErrAgreementUnavailable
	PurposeCode string    // mã mục đích của cấp quyền (vd khuyen-nong)
	RefPrefix   string    // tiền tố mã thỏa thuận: <RefPrefix>/<MST>/<yyyymmdd>
	Label       string    // tên bên nhận trên màn HTX
}

// AgreementItem là một mục của mẫu thỏa thuận chia sẻ (phụ lục A, người dùng duyệt 29/11).
type AgreementItem struct {
	FieldGroup string `json:"field_group"`
	Group      int    `json:"group"`   // nhóm của phụ lục A (1, 2, 3)
	Default    bool   `json:"default"` // chọn sẵn (nhóm 1–2); nhóm 3 HTX tích riêng
	Label      string `json:"label"`
}

// AgreementTemplate là mẫu thỏa thuận chia sẻ hồ sơ HTX: nhóm 0 (định danh) luôn có nên không nằm trong mẫu.
var AgreementTemplate = []AgreementItem{
	{partyport.FieldGroupProfile, 1, true, "Hồ sơ HTX: địa chỉ trụ sở, ngày thành lập, diện tích đăng ký, vị trí trụ sở, số nông hộ xã viên"},
	{partyport.FieldGroupProduction, 2, true, "Số liệu sản xuất tổng hợp theo HTX: số thửa và tổng diện tích, vụ đang mở, sản lượng, tiến độ quy trình"},
	{partyport.FieldGroupRepresentative, 3, false, "Người đại diện (họ tên, số điện thoại)"},
	{partyport.FieldGroupPlots, 3, false, "Danh sách thửa của HTX (không hình học, không theo hộ)"},
}

// AgreementGrant là đầu vào tạo cấp quyền theo thỏa thuận trong giao dịch nhận quyền (tenant bên cấp = tenant của tx).
type AgreementGrant struct {
	GrantID      uuid.UUID
	Grantor      uuid.UUID // tenant HTX (bên cấp)
	Grantee      uuid.UUID // tenant bên nhận (AgreementParty.Tenant)
	PurposeCode  string
	Subject      uuid.UUID // Nút HTX
	Proposer     uuid.UUID // tài khoản đã lập neo (bên yêu cầu chia sẻ)
	Actor        uuid.UUID // người dùng HTX ký (người duyệt)
	AgreementRef string
	FieldGroups  []string
	At           time.Time
	IdemKey      string
}

// AgreementGrantView là một cấp quyền hồ sơ HTX (htx_profile) của Nút HTX.
type AgreementGrantView struct {
	GrantID      uuid.UUID
	Status       string // proposed | active | revoked
	PurposeCode  string
	FieldGroups  []string
	AgreementRef string
	ValidFrom    time.Time
	ValidTo      time.Time
	ApprovedAt   *time.Time
	RevokedAt    *time.Time
	RevokeReason *string
}

// Agreements là sổ cấp quyền của lõi (pf/party app.Sharing) cho thỏa thuận chia sẻ hồ sơ HTX.
type Agreements interface {
	// GrantAgreementTx tạo cấp quyền htx_profile đang hiệu lực trong tx (đã ở tenant bên cấp).
	GrantAgreementTx(ctx context.Context, tx pgx.Tx, in AgreementGrant) error
	// AgreementGrants liệt kê cấp quyền hồ sơ HTX của Nút org ở tenant tid.
	AgreementGrants(ctx context.Context, tid, org uuid.UUID) ([]AgreementGrantView, error)
	// RevokeAgreement thu hồi cấp quyền grant của Nút org (người thu hồi actor, lý do reason).
	RevokeAgreement(ctx context.Context, tid, org, actor, grant uuid.UUID, reason string) (AgreementGrantView, error)
}

// ClaimAgreement là phần thỏa thuận của báo cáo nhận quyền (ghi vào details của dòng sổ claimed).
type ClaimAgreement struct {
	AgreementRef string    `json:"agreement_ref"`
	GrantID      uuid.UUID `json:"grant_id"`
	FieldGroups  []string  `json:"field_groups"`
}

// SelfState là màn nhận quyền của người dùng HTX.
type SelfState struct {
	Anchor  Anchor
	Party   *AgreementParty // bên nhận thỏa thuận theo bên lập neo; nil = không có thỏa thuận
	Offered bool            // còn hỏi ký thỏa thuận: có bên nhận, neo chưa nhận quyền
	Grants  []AgreementGrantView
}

// selfPrincipal: người dùng HTX (coop_manager) gắn Nút.
func selfPrincipal(ctx context.Context) (authz.Principal, error) {
	p, err := authz.Require(ctx, authz.RoleCoopManager)
	if err != nil {
		return p, err
	}
	if p.OrgRef == uuid.Nil {
		return p, problem.Forbidden.WithDetail("tài khoản HTX chưa gắn Nút HTX (org_ref)")
	}
	return p, nil
}

// SelfState trả neo của Nút người gọi (không có → ErrNotFound), bên nhận thỏa thuận và cấp quyền hồ sơ HTX của Nút.
func (s *Service) SelfState(ctx context.Context) (SelfState, error) {
	p, err := selfPrincipal(ctx)
	if err != nil {
		return SelfState{}, err
	}
	var out SelfState
	if err := s.tx(ctx, p.TenantID, func(tx pgx.Tx) error {
		a, err := store.ByOrg(ctx, tx, p.OrgRef)
		if err != nil {
			return err
		}
		if a == nil {
			return ErrNotFound
		}
		return s.load(ctx, tx, a.AnchorID, &out.Anchor)
	}); err != nil {
		return SelfState{}, err
	}
	if party, ok := s.AgreementParties[out.Anchor.CreatedByKind]; ok {
		out.Party = &party
	}
	out.Offered = out.Party != nil && out.Anchor.Status != domain.StatusClaimed
	if out.Grants, err = s.Agreements.AgreementGrants(ctx, p.TenantID, p.OrgRef); err != nil {
		return SelfState{}, err
	}
	return out, nil
}

// SelfClaimInput là đầu vào HTX tự nhận quyền.
type SelfClaimInput struct {
	MST         string
	Accepted    bool     // ký thỏa thuận chia sẻ cho bên nhận
	FieldGroups []string // nhóm trường đồng ý (≥ 1 khi ký)
	IdemKey     string
}

// SelfClaim nhận quyền neo của Nút người gọi; ký → tạo cấp quyền cho bên nhận cùng giao dịch.
func (s *Service) SelfClaim(ctx context.Context, in SelfClaimInput) (ClaimReport, error) {
	p, err := selfPrincipal(ctx)
	if err != nil {
		return ClaimReport{}, err
	}
	if in.IdemKey == "" {
		return ClaimReport{}, problem.IdempotencyRequired
	}
	ci := ClaimInput{TargetOrgRef: p.OrgRef, AccountRef: p.ActorRef, VerifiedMST: in.MST,
		VerificationRef: "tai-khoan-htx:" + p.ActorRef.String(), IdemKey: in.IdemKey}
	switch groups, ok := agreementGroups(in.FieldGroups); {
	case !in.Accepted && len(in.FieldGroups) > 0:
		return ClaimReport{}, problem.Validation.WithField("agreement.field_groups", "chỉ chọn nhóm trường khi ký thỏa thuận")
	case in.Accepted && !ok:
		return ClaimReport{}, problem.Validation.WithField("agreement.field_groups", "≥ 1 nhóm trong: "+strings.Join(partyport.FieldGroups, ", "))
	case in.Accepted:
		ci.agreement = groups
	}
	var id uuid.UUID
	if err := s.tx(ctx, p.TenantID, func(tx pgx.Tx) error {
		a, err := store.ByOrg(ctx, tx, p.OrgRef)
		if a != nil {
			id = a.AnchorID
		}
		return err
	}); err != nil {
		return ClaimReport{}, err
	}
	if id == uuid.Nil {
		return ClaimReport{}, ErrNotFound
	}
	return s.claim(ctx, p, id, ci, nil)
}

// agreementGroups kiểm và sắp nhóm trường theo thứ tự partyport.FieldGroups (bỏ trùng); ok = false khi rỗng hoặc lạ.
func agreementGroups(in []string) ([]string, bool) {
	out := []string{}
	for _, g := range partyport.FieldGroups {
		if slices.Contains(in, g) {
			out = append(out, g)
		}
	}
	for _, g := range in {
		if !slices.Contains(partyport.FieldGroups, g) {
			return nil, false
		}
	}
	return out, len(out) > 0
}

// newAgreement lập phần thỏa thuận của báo cáo nhận quyền neo a: bên nhận theo bên lập neo, mã thỏa thuận
// <RefPrefix>/<MST>/<ngày ký theo giờ Việt Nam>, mã cấp quyền sẽ tạo.
func (s *Service) newAgreement(a *store.Anchor, groups []string, at time.Time) (*ClaimAgreement, AgreementParty, error) {
	party, ok := s.AgreementParties[a.CreatedByKind]
	switch {
	case !ok:
		return nil, party, ErrAgreementNotOffered
	case party.Tenant == uuid.Nil:
		return nil, party, ErrAgreementUnavailable
	}
	ref := party.RefPrefix + "/" + *a.MST + "/" + at.In(clock.Zone()).Format("20060102")
	return &ClaimAgreement{AgreementRef: ref, GrantID: ids.New(), FieldGroups: groups}, party, nil
}

// SelfRevoke thu hồi cấp quyền hồ sơ HTX grant của Nút người gọi (lý do 10–500 ký tự).
func (s *Service) SelfRevoke(ctx context.Context, grant uuid.UUID, reason string) (AgreementGrantView, error) {
	p, err := selfPrincipal(ctx)
	if err != nil {
		return AgreementGrantView{}, err
	}
	return s.Agreements.RevokeAgreement(ctx, p.TenantID, p.OrgRef, p.ActorRef, grant, reason)
}
