package app

// HTX tự nhận quyền neo và ký thỏa thuận chia sẻ cho KN (NDC-HTX-CLAIM-AGREEMENT #318; ADR-0061 mục 2 bước 2, 4, 6,
// phụ lục A, bổ sung 30/11 — HTX nhận quyền bằng cách gọi sổ định danh ở lõi). Người dùng HTX (vai coop_manager, org_ref
// = Nút HTX) gọi thẳng lõi qua App HTX (htx-app) và web /htx:
//
//   - SelfState: neo của Nút người gọi, mẫu thỏa thuận (nhóm 1–2 chọn sẵn, mục nhóm 3 tích riêng) và cấp quyền của Nút.
//   - SelfClaim: nhận quyền theo MST (quy tắc ADR-0052 của claim: một lần mỗi neo, lũy đẳng, 409 cho bên thua). Tài
//     khoản coop_manager đã kích hoạt trên Nút của neo + MST HTX nhập khớp MST neo là chứng cứ xác minh. Ký thỏa thuận →
//     CÙNG giao dịch ghi agreement_ref vào dòng sổ claimed + bảng chiếu neo và tạo share_grant htx_profile cho KN
//     (Agreements, pf/party app). Chỉ neo do KN lập mới có thỏa thuận (KN lập neo = bên yêu cầu chia sẻ, R-56).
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

// ErrAgreementNotOffered: thỏa thuận chia sẻ cho KN chỉ có với neo do KN lập.
var ErrAgreementNotOffered = problem.New(http.StatusUnprocessableEntity, "cooperative.htx_anchor_agreement_not_offered",
	"Neo không do App Khuyến nông lập — không có thỏa thuận chia sẻ cho KN")

// PurposeKN là mã mục đích của cấp quyền theo thỏa thuận chia sẻ HTX → KN.
const PurposeKN = "khuyen-nong"

// AgreementItem là một mục của mẫu thỏa thuận chia sẻ (phụ lục A, người dùng duyệt 29/11).
type AgreementItem struct {
	FieldGroup string `json:"field_group"`
	Group      int    `json:"group"`   // nhóm của phụ lục A (1, 2, 3)
	Default    bool   `json:"default"` // chọn sẵn (nhóm 1–2); nhóm 3 HTX tích riêng
	Label      string `json:"label"`
}

// AgreementTemplate là mẫu thỏa thuận chia sẻ HTX → KN: nhóm 0 (định danh) luôn có nên không nằm trong mẫu.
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
	Subject      uuid.UUID // Nút HTX
	Proposer     uuid.UUID // tài khoản KN đã lập neo (bên yêu cầu chia sẻ)
	Actor        uuid.UUID // người dùng HTX ký (người duyệt)
	AgreementRef string
	FieldGroups  []string
	At           time.Time
	IdemKey      string
}

// AgreementGrantView là một cấp quyền theo thỏa thuận của Nút HTX.
type AgreementGrantView struct {
	GrantID      uuid.UUID
	Status       string // active | revoked
	FieldGroups  []string
	AgreementRef string
	ValidFrom    time.Time
	ValidTo      time.Time
	ApprovedAt   *time.Time
	RevokedAt    *time.Time
	RevokeReason *string
}

// Agreements là sổ cấp quyền của lõi (pf/party app.Sharing) cho thỏa thuận chia sẻ HTX → KN.
type Agreements interface {
	// GrantAgreementTx tạo cấp quyền htx_profile đang hiệu lực trong tx (đã ở tenant bên cấp).
	GrantAgreementTx(ctx context.Context, tx pgx.Tx, in AgreementGrant) error
	// AgreementGrants liệt kê cấp quyền theo thỏa thuận của Nút org ở tenant tid.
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
	Offered bool // còn hỏi ký thỏa thuận: neo do KN lập, chưa nhận quyền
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

// SelfState trả neo của Nút người gọi (không có → ErrNotFound) và cấp quyền theo thỏa thuận của Nút.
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
	out.Offered = out.Anchor.CreatedByKind == domain.CreatedByExtension && out.Anchor.Status != domain.StatusClaimed
	if out.Grants, err = s.Agreements.AgreementGrants(ctx, p.TenantID, p.OrgRef); err != nil {
		return SelfState{}, err
	}
	return out, nil
}

// SelfClaimInput là đầu vào HTX tự nhận quyền.
type SelfClaimInput struct {
	MST         string
	Accepted    bool     // ký thỏa thuận chia sẻ cho KN
	FieldGroups []string // nhóm trường đồng ý (≥ 1 khi ký)
	IdemKey     string
}

// SelfClaim nhận quyền neo của Nút người gọi; ký → tạo cấp quyền cho KN cùng giao dịch.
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

// agreementRef là mã thỏa thuận lõi sinh khi HTX ký: TTCS-KN/<MST>/<ngày ký theo giờ Việt Nam>.
func agreementRef(mst string, at time.Time) string {
	return "TTCS-KN/" + mst + "/" + at.In(clock.Zone()).Format("20060102")
}

// newAgreement lập phần thỏa thuận của báo cáo nhận quyền neo a (mã thỏa thuận, mã cấp quyền sẽ tạo).
func newAgreement(a *store.Anchor, groups []string, at time.Time) (*ClaimAgreement, error) {
	if a.CreatedByKind != domain.CreatedByExtension {
		return nil, ErrAgreementNotOffered
	}
	return &ClaimAgreement{AgreementRef: agreementRef(*a.MST, at), GrantID: ids.New(), FieldGroups: groups}, nil
}

// SelfRevoke thu hồi cấp quyền theo thỏa thuận grant của Nút người gọi (lý do 10–500 ký tự).
func (s *Service) SelfRevoke(ctx context.Context, grant uuid.UUID, reason string) (AgreementGrantView, error) {
	p, err := selfPrincipal(ctx)
	if err != nil {
		return AgreementGrantView{}, err
	}
	return s.Agreements.RevokeAgreement(ctx, p.TenantID, p.OrgRef, p.ActorRef, grant, reason)
}
