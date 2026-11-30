package app

// Bề mặt sổ neo HTX ở lõi cho tài khoản dịch vụ của các hệ (NDC-ANCHOR-SERVICE #316, ADR-0061 mục 2 bước 1–3, bổ sung
// 30/11):
//
//   - ConnectorCreate (App KN, vai kn_anchor_sync; MKG, vai mkg_anchor_sync — #329): lõi tạo Nút HTX + neo tạm,
//     created_by_kind suy từ vai (kn | mkg); bắt buộc khóa idempotency (gọi lại → cùng neo); trùng MST → 409 kèm
//     existing_anchor_id (ADR-0052).
//   - ConnectorLookup (kn_anchor_sync, mkg_anchor_sync hoặc htx_anchor_sync): tra neo theo MST chuẩn hóa.
//   - ConnectorClaim (App HTX, vai htx_anchor_sync): nhận quyền theo quy tắc ADR-0052 (một lần mỗi neo, lũy đẳng).
//   - Mọi lời gọi đã qua kiểm vai ghi một dòng vết kiểm toán pf_party.htx_anchor_connector_call: thành công cùng giao
//     dịch với dữ liệu, lỗi ở giao dịch riêng sau khi lùi. Không ghi được → ErrAuditUnavailable, không trả dữ liệu.
//   - ClaimFeed: nguồn feed tích hợp htx_anchor_claims (neo đã nhận quyền) cho job dựng feed của pf/apiclient.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/anchor/domain"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/anchor/store"
	partyport "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/port"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/authz"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/ids"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/problem"
)

// ErrAuditUnavailable: không ghi được vết kiểm toán lời gọi của tài khoản dịch vụ → không trả dữ liệu (đóng khi lỗi).
var ErrAuditUnavailable = problem.New(http.StatusServiceUnavailable, "cooperative.htx_anchor_audit_unavailable",
	"Không ghi được vết kiểm toán lời gọi neo HTX — thử lại sau")

// ErrUnknownFeed: tập/đơn vị công bố lạ với nguồn feed neo đã nhận quyền.
var ErrUnknownFeed = problem.New(http.StatusNotFound, "cooperative.htx_anchor_feed_unknown", "Nguồn feed neo HTX không phục vụ tập này")

// FeedHTXAnchorClaims là tên feed tích hợp (contracts/integration/feeds/htx_anchor_claims.v1.json; cùng tên với
// apiclient/port.FeedHTXAnchorClaims — pf/apiclient phụ thuộc pf/party nên lõi không import ngược).
const FeedHTXAnchorClaims = "htx_anchor_claims"

var outcomeRe = regexp.MustCompile(`^[a-z][a-z0-9_.]{1,99}$`)

// record ghi dòng vết kiểm toán trong giao dịch tx (call nil = không phải lời gọi của tài khoản dịch vụ).
func record(ctx context.Context, tx pgx.Tx, call *store.ConnectorCall, outcome string, anchorID uuid.UUID) error {
	if call == nil {
		return nil
	}
	c := *call
	c.Outcome = outcome
	if anchorID != uuid.Nil {
		c.AnchorID = &anchorID
	}
	if err := store.InsertConnectorCall(ctx, tx, c); err != nil {
		return ErrAuditUnavailable.WithCause(err)
	}
	return nil
}

// recordFailure ghi dòng vết kiểm toán của lời gọi lỗi ở giao dịch riêng rồi trả lại lỗi gốc.
func (s *Service) recordFailure(ctx context.Context, call store.ConnectorCall, cause error) error {
	outcome, anchorID := "internal_error", uuid.Nil
	if p := problem.From(cause); p != nil {
		if outcomeRe.MatchString(p.Code) {
			outcome = p.Code
		}
		if v, ok := p.Extra["existing_anchor_id"].(string); ok {
			anchorID, _ = uuid.Parse(v)
		}
	}
	if err := s.tx(ctx, call.TenantID, func(tx pgx.Tx) error { return record(ctx, tx, &call, outcome, anchorID) }); err != nil {
		return ErrAuditUnavailable.WithCause(errors.Join(err, cause))
	}
	return cause
}

func (s *Service) connectorCall(ctx context.Context, op, idemKey string, roles ...string) (authz.Principal, store.ConnectorCall, error) {
	p, err := authz.Require(ctx, roles...)
	if err != nil {
		return p, store.ConnectorCall{}, err
	}
	c := store.ConnectorCall{ID: ids.New(), TenantID: p.TenantID, Operation: op, ActorRef: p.ActorRef, CalledAt: s.Clock.Now()}
	if idemKey != "" {
		c.IdemKey = &idemKey
	}
	return p, c, nil
}

// ConnectorCreateInput là đầu vào lập HTX tạm từ App KN hoặc MKG: chỉ tên, xã, MST (tùy chọn) — không người đại diện,
// không PII.
type ConnectorCreateInput struct {
	Name        string
	CommuneCode string
	MST         string // rỗng = chưa có MST → neo mã tạm
	IdemKey     string
}

// ConnectorCreate lập Nút HTX + neo tạm cho tài khoản dịch vụ App KN hoặc MKG. Bên lập (created_by_kind) suy từ vai, không
// lấy từ thân yêu cầu; token mang cả hai vai → 403. Trả (neo, đã có theo IdemKey).
//
//   - App KN (kn): Nút HTX đặt dưới Nút công tác của token (org_ref = TTKN tỉnh) — party kiểm xã thuộc địa bàn, RLS phạm vi
//     Nút của pf_coop (p_scope) thấy hồ sơ vừa tạo.
//   - MKG (mkg, #329): phạm vi cả tenant như Nút MKG; Nút HTX đứng độc lập vì cây tổ chức không cho HTX dưới Nút MKG
//     (party/domain.AllowedParent). Lời gọi chạy không gắn Nút (bỏ org_ref của token nếu có): app.node_id = Nút MKG
//     làm RLS p_scope của pf_coop chặn hồ sơ của Nút HTX độc lập.
func (s *Service) ConnectorCreate(ctx context.Context, in ConnectorCreateInput) (Anchor, bool, error) {
	p, call, err := s.connectorCall(ctx, "create", in.IdemKey, partyport.RoleAnchorSync, partyport.RoleMKGAnchorSync)
	if err != nil {
		return Anchor{}, false, err
	}
	if m, err := domain.NormalizeMST(in.MST); err == nil {
		call.MST = &m
	}
	by, parent := domain.CreatedByExtension, p.OrgRef
	if p.Has(partyport.RoleMKGAnchorSync) {
		if p.Has(partyport.RoleAnchorSync) {
			return Anchor{}, false, s.recordFailure(ctx, call, problem.Forbidden.WithDetail("tài khoản dịch vụ chỉ mang vai của một hệ"))
		}
		by, parent = domain.CreatedByMKG, uuid.Nil
		p.OrgRef = uuid.Nil
		ctx = authz.WithPrincipal(ctx, p)
	}
	a, replayed, err := s.create(ctx, p, CreateInput{CreatedBy: by, MST: in.MST, IdemKey: in.IdemKey,
		NewCooperative: &partyport.CooperativeRegistration{Name: in.Name, CommuneCode: strings.TrimSpace(in.CommuneCode), ParentRef: parent}}, &call)
	if err != nil {
		return Anchor{}, false, s.recordFailure(ctx, call, err)
	}
	return a, replayed, nil
}

// ConnectorLookup tra neo theo MST chuẩn hóa cho tài khoản dịch vụ App KN; không có → ErrNotFound.
func (s *Service) ConnectorLookup(ctx context.Context, raw string) (Anchor, error) {
	_, call, err := s.connectorCall(ctx, "lookup", "", partyport.RoleAnchorSync, partyport.RoleMKGAnchorSync, partyport.RoleHTXAnchorSync)
	if err != nil {
		return Anchor{}, err
	}
	mst, err := normMST(raw)
	if err != nil {
		return Anchor{}, s.recordFailure(ctx, call, err)
	}
	call.MST = &mst
	var out Anchor
	found := false
	err = s.tx(ctx, call.TenantID, func(tx pgx.Tx) error {
		a, err := store.ByKey(ctx, tx, mst)
		if err != nil {
			return err
		}
		if a == nil {
			return record(ctx, tx, &call, "not_found", uuid.Nil)
		}
		found = true
		if err := s.load(ctx, tx, a.AnchorID, &out); err != nil {
			return err
		}
		return record(ctx, tx, &call, "found", a.AnchorID)
	})
	if err != nil {
		return Anchor{}, s.recordFailure(ctx, call, err)
	}
	if !found {
		return Anchor{}, ErrNotFound
	}
	return out, nil
}

// ConnectorClaim nhận quyền neo cho tài khoản dịch vụ hệ HTX (không chạy thử): HTX thật đã kích hoạt tài khoản và xác
// minh MST trên hệ của mình gửi account_ref, verified_mst, verification_ref (target_org_ref tùy chọn).
func (s *Service) ConnectorClaim(ctx context.Context, id uuid.UUID, in ClaimInput) (ClaimReport, error) {
	p, call, err := s.connectorCall(ctx, "claim", in.IdemKey, partyport.RoleHTXAnchorSync)
	if err != nil {
		return ClaimReport{}, err
	}
	in.DryRun = false
	call.AnchorID = &id
	if m, err := domain.NormalizeMST(in.VerifiedMST); err == nil {
		call.MST = &m
	}
	rep, err := s.claim(ctx, p, id, in, &call)
	if err != nil {
		return ClaimReport{}, s.recordFailure(ctx, call, err)
	}
	return rep, nil
}

// ClaimFeed là nguồn feed htx_anchor_claims (apiclient/port.PublishedSource): mọi neo đã nhận quyền của tenant lưu ký,
// đọc bằng vai r_party của module (R-05). Không tài khoản HTX, không người xác minh, không PII.
type ClaimFeed struct{ Svc *Service }

// claimRecord là một bản ghi của hợp đồng htx_anchor_claims.v1.
type claimRecord struct {
	AnchorID     string `json:"anchor_id"`
	MST          string `json:"mst"`
	ProvinceCode string `json:"province_code"`
	CreatedBy    string `json:"created_by"`
	OrgRef       string `json:"org_ref"`
	ClaimedAt    string `json:"claimed_at"`
}

var provinceCodeRe = regexp.MustCompile(`^[0-9]{2}$`)

// PublishedRecords trả mọi neo đã nhận quyền của tenant publisher (mã tỉnh publisherCode vào bản ghi), sắp theo anchor_id.
func (f ClaimFeed) PublishedRecords(ctx context.Context, dataset string, publisher uuid.UUID, publisherCode string) ([]json.RawMessage, error) {
	if dataset != FeedHTXAnchorClaims || publisher == uuid.Nil || !provinceCodeRe.MatchString(publisherCode) {
		return nil, ErrUnknownFeed.WithDetail(dataset)
	}
	var out []json.RawMessage
	err := f.Svc.tx(ctx, publisher, func(tx pgx.Tx) error {
		as, err := store.Claimed(ctx, tx)
		if err != nil {
			return err
		}
		for _, a := range as { // CHECK của bảng chiếu: claimed luôn có mst và claimed_at
			b, err := json.Marshal(claimRecord{AnchorID: a.AnchorID.String(), MST: *a.MST, ProvinceCode: publisherCode,
				CreatedBy: a.CreatedByKind, OrgRef: a.OrgRef.String(), ClaimedAt: a.ClaimedAt.UTC().Format(time.RFC3339Nano)})
			if err != nil {
				return err
			}
			out = append(out, b)
		}
		return nil
	})
	return out, err
}
