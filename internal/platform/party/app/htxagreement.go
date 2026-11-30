package app

// Cấp quyền theo thỏa thuận chia sẻ HTX → App KN (NDC-HTX-CLAIM-AGREEMENT #318; ADR-0061 mục 2 bước 4, 6; phụ lục A).
// Sổ neo (anchor/app.SelfClaim) gọi khi HTX tự nhận quyền và ký thỏa thuận; HTX xem và thu hồi cấp quyền của chính
// Nút mình (anchor/app.SelfState, SelfRevoke). Kiểm vai coop_manager + Nút ở anchor/app; ở đây chỉ ghi sổ.
//
//   - Bên cấp = tenant của HTX (tenant lưu ký), bên nhận = tenant App KN (KNTenant — AG_KN_TENANT_ID của triển khai;
//     chưa cấu hình → 503, giao dịch nhận quyền lùi cả).
//   - Sổ share_grant_event: 'proposed' rồi 'approved' trong cùng giao dịch. proposed_by = tài khoản KN đã lập neo (bên yêu
//     cầu chia sẻ), người duyệt = người dùng HTX ký thỏa thuận — giữ R-56 (CHECK approved_by <> proposed_by). Không qua
//     cap/workflow: chủ dữ liệu tự ký, không phải quản trị duyệt hộ.
//   - Điều khoản: htx_profile, field_subject_ref = Nút HTX, field_groups HTX chọn, purpose_code khuyen-nong,
//     basis_ref = agreement_ref; hiệu lực 5 năm (trần maxShareValidity), vẫn chịu rà soát định kỳ.
//   - Bảng chiếu bên nhận + sự kiện pf.party.share_grant.approved như Approve; thu hồi dùng chung revokeTx với Revoke.

import (
	"context"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	anchorapp "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/anchor/app"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/port"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/store"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/ids"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/ledger"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/problem"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/tenant"
)

var _ anchorapp.Agreements = (*Sharing)(nil)

// htxAgreementPurpose là mục đích (văn bản) của cấp quyền theo thỏa thuận.
const htxAgreementPurpose = "Thỏa thuận chia sẻ hồ sơ HTX cho App Khuyến nông (ADR-0061 phụ lục A)"

// GrantAgreementTx tạo cấp quyền htx_profile đang hiệu lực cho KN trong tx (đã ở tenant bên cấp in.Grantor).
func (s *Sharing) GrantAgreementTx(ctx context.Context, tx pgx.Tx, in anchorapp.AgreementGrant) error {
	switch {
	case s.KNTenant == uuid.Nil:
		return ErrDependency.WithDetail("chưa cấu hình tenant App Khuyến nông (AG_KN_TENANT_ID)")
	case s.KNTenant == in.Grantor:
		return ErrDependency.WithDetail("tenant App Khuyến nông trùng tenant HTX — kiểm AG_KN_TENANT_ID")
	}
	groups, ok := normFieldGroups(in.FieldGroups)
	if !ok {
		return problem.Validation.WithField("agreement.field_groups", "≥ 1 nhóm trong: profile, production, representative, plots")
	}
	n, err := store.OrgByRef(ctx, tx, in.Subject, false)
	if err != nil {
		return err
	}
	if n == nil || !n.Active || n.Kind != port.OrgCooperative {
		return problem.Validation.WithDetail("Nút nhận quyền không phải HTX đang hoạt động")
	}
	purpose, basis, subject := anchorapp.PurposeKN, in.AgreementRef, in.Subject
	terms := store.Terms{Class: store.ClassPartner, PurposeCode: &purpose, BasisRef: &basis, FieldSubjectRef: &subject, FieldGroups: groups}
	kinds := []string{port.KindHTXProfile}
	from, to := in.At.UTC(), in.At.UTC().AddDate(5, 0, 0)
	ev := func(action, idem string) store.GrantEvent {
		return store.GrantEvent{ID: ids.New(), TenantID: in.Grantor, GrantID: in.GrantID, Action: action, Grantee: s.KNTenant, Kinds: kinds,
			Purpose: htxAgreementPurpose, ValidFrom: from, ValidTo: to, ProposedBy: in.Proposer, EventTime: in.At, ActorRef: in.Actor, IdemKey: idem}
	}
	proposed, approved := ev("proposed", "share:propose:"+in.IdemKey), ev("approved", "share:approve:"+in.GrantID.String())
	if err := ledger.Classify(store.InsertGrantEvent(ctx, tx, &proposed)); err != nil {
		return err
	}
	if err := ledger.Classify(store.InsertGrantTerms(ctx, tx, in.Grantor, in.GrantID, in.Actor, terms, in.At, "share:terms:"+in.IdemKey)); err != nil {
		return err
	}
	if err := ledger.Classify(store.InsertGrantEvent(ctx, tx, &approved)); err != nil {
		return err
	}
	at := in.At.UTC()
	g := store.Grant{TenantID: in.Grantor, GrantID: in.GrantID, Grantee: s.KNTenant, Kinds: kinds, Purpose: htxAgreementPurpose, ValidFrom: from,
		ValidTo: to, Status: "active", ProposedBy: in.Proposer, ProposedAt: at, ApprovedBy: &in.Actor, ApprovedAt: &at, LastEventID: approved.ID,
		LastSeq: approved.Seq, UpdatedAt: at, Terms: &terms}
	if err := store.PutGrant(ctx, tx, g); err != nil {
		return err
	}
	if err := tenant.Within(ctx, tx, tenant.MintGrant(in.Grantor, s.KNTenant), func() error {
		return store.PutInbound(ctx, tx, store.Inbound{TenantID: s.KNTenant, GrantID: in.GrantID, Grantor: in.Grantor, Kinds: kinds,
			ValidFrom: from, ValidTo: to, Status: "active"})
	}); err != nil {
		return err
	}
	return enqueueGrantEvent(ctx, tx, approved, &terms)
}

// agreementView chiếu một cấp quyền theo thỏa thuận cho màn HTX.
func agreementView(g store.Grant) anchorapp.AgreementGrantView {
	return anchorapp.AgreementGrantView{GrantID: g.GrantID, Status: g.Status, FieldGroups: g.Terms.FieldGroups, AgreementRef: deref(g.Terms.BasisRef),
		ValidFrom: g.ValidFrom, ValidTo: g.ValidTo, ApprovedAt: g.ApprovedAt, RevokedAt: g.RevokedAt, RevokeReason: g.RevokeReason}
}

// isAgreement: cấp quyền theo thỏa thuận HTX → KN của Nút org.
func isAgreement(g *store.Grant, org uuid.UUID) bool {
	return g != nil && g.Terms != nil && g.Terms.FieldSubjectRef != nil && *g.Terms.FieldSubjectRef == org &&
		deref(g.Terms.PurposeCode) == anchorapp.PurposeKN && slices.Contains(g.Kinds, port.KindHTXProfile)
}

// AgreementGrants liệt kê cấp quyền theo thỏa thuận của Nút org ở tenant tid.
func (s *Sharing) AgreementGrants(ctx context.Context, tid, org uuid.UUID) ([]anchorapp.AgreementGrantView, error) {
	out := []anchorapp.AgreementGrantView{}
	err := tenant.WithTenantTx(ctx, s.DB, tid, func(tx pgx.Tx) error {
		gs, err := store.GrantsBySubject(ctx, tx, org, anchorapp.PurposeKN)
		for _, g := range gs {
			if isAgreement(&g, org) {
				out = append(out, agreementView(g))
			}
		}
		return err
	})
	return out, err
}

// RevokeAgreement thu hồi cấp quyền grant của Nút org (cấp quyền của Nút khác → không thấy). Gọi lại của chính người thu
// hồi → trả bản đã thu hồi.
func (s *Sharing) RevokeAgreement(ctx context.Context, tid, org, actor, grant uuid.UUID, reason string) (anchorapp.AgreementGrantView, error) {
	reason = strings.TrimSpace(reason)
	if n := len([]rune(reason)); n < 10 || n > 500 {
		return anchorapp.AgreementGrantView{}, problem.Validation.WithField("reason", "10–500 ký tự")
	}
	var out store.Grant
	err := tenant.WithTenantTx(ctx, s.DB, tid, func(tx pgx.Tx) error {
		g, err := store.GrantByID(ctx, tx, grant, true)
		if err != nil {
			return err
		}
		if !isAgreement(g, org) {
			return ErrShareGrantNotFound
		}
		if g.Status == "revoked" {
			if g.RevokedBy != nil && *g.RevokedBy == actor {
				out = *g
				return nil
			}
			return ErrShareGrantState
		}
		if err := s.revokeTx(ctx, tx, tid, actor, g, reason, s.Clock.Now()); err != nil {
			return err
		}
		out = *g
		return nil
	})
	if err != nil {
		return anchorapp.AgreementGrantView{}, err
	}
	return agreementView(out), nil
}
