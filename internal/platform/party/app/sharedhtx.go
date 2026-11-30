package app

// Hợp đồng đọc hồ sơ HTX của bên nhận (NDC-SHARE-FIELD-SCOPE, #317; ADR-0061 mục 2 bước 4–6, phụ lục A, bổ sung
// 30/11): GET /v1/shared/htx-profiles. Bên nhận (tài khoản dịch vụ, vai mkg_sync — port.RolePartnerSync) liệt kê cấp
// quyền loại htx_profile của mình ở bảng chiếu share_grant_inbound (mọi trạng thái), kiểm phía bên cấp (dòng share_grant
// cùng mã, đúng bên nhận), rồi đọc ở tenant bên cấp bằng bằng chứng H4 (RLS vẫn áp, không BYPASSRLS). Dữ liệu HTX
// do hệ HTX đưa xuống qua cổng port.SharedHTXData (pf/cooperative cài đặt, gốc lắp ráp nối) ở tenant bên cấp
// (tenant.WithGrant) — lõi không đọc bảng hay view của hệ HTX, chỉ gác bằng cấp quyền:
//
//   - Nhóm 0 (xã từ Nút lõi; trạng thái xác nhận, claimed_at): luôn có với mọi cấp quyền đã từng duyệt — kể cả đã thu
//     hồi hoặc hết hạn (phụ lục A "Thu hồi cấp quyền → ẩn ngay nhóm 1–3, giữ nhóm 0"). MST và mã neo: null tới khi sổ
//     định danh ở lõi (#316) gộp.
//   - Nhóm 1–3: chỉ khi cấp quyền ĐANG hiệu lực (active ở cả hai phía, trong hạn) và có nhóm đó trong field_groups —
//     nhóm không cấp thì không đọc. Thu hồi ghi bảng chiếu hai phía trong cùng giao dịch → lần đọc kế tiếp chỉ nhóm 0.
//
// Mỗi cấp quyền đọc được ghi một dòng partner_read_log ở tenant bên cấp (qua điểm kiểm soát xuất partner_share)
// TRƯỚC khi trả dữ liệu; không ghi được → 503, không trả gì.

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/port"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/store"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/authz"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/tenant"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/vault/identity/client"
)

// Trạng thái cấp quyền trong hợp đồng đọc hồ sơ HTX.
const (
	SharedGrantActive  = "active"  // nhóm 1–3 theo field_groups
	SharedGrantRevoked = "revoked" // chỉ nhóm 0
	SharedGrantExpired = "expired" // chỉ nhóm 0 (ngoài [valid_from, valid_to))
)

// SharedHTXProfile là hồ sơ một HTX bên nhận đọc được qua một cấp quyền htx_profile.
type SharedHTXProfile struct {
	GrantID, Grantor uuid.UUID
	GrantStatus      string
	CooperativeRef   uuid.UUID
	// Nhóm 0.
	CommuneCode  string
	Confirmation port.SharedConfirmation
	// FieldGroups: nhóm trường có hiệu lực ở lần đọc này (rỗng khi cấp quyền không còn hiệu lực).
	FieldGroups []string
	// Nhóm 1–3: nil = không được chia sẻ ở lần đọc này.
	Profile        *port.SharedProfile
	Production     *port.SharedProduction
	Representative *KNPerson
	Plots          []port.SharedPlot
}

// SharedHTXPage là một trang hồ sơ HTX, con trỏ theo grant_id.
type SharedHTXPage struct {
	Items []SharedHTXProfile
	Next  *uuid.UUID
}

const sharedHTXEndpoint = "GET /v1/shared/htx-profiles"

// SharedHTXProfiles trả hồ sơ HTX mà tenant người gọi (bên nhận) được cấp quyền htx_profile, phân trang theo grant_id.
func (s *Sharing) SharedHTXProfiles(ctx context.Context, after uuid.UUID, limit int) (SharedHTXPage, error) {
	p, err := authz.Require(ctx, port.RolePartnerSync)
	if err != nil {
		return SharedHTXPage{}, err
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var rows []store.Inbound
	if err := tenant.WithTenantTx(ctx, s.DB, p.TenantID, func(tx pgx.Tx) error {
		var e error
		rows, e = store.InboundByKind(ctx, tx, port.KindHTXProfile, after, limit+1)
		return e
	}); err != nil {
		return SharedHTXPage{}, err
	}
	var pg SharedHTXPage
	if len(rows) > limit {
		rows = rows[:limit]
		n := rows[limit-1].GrantID
		pg.Next = &n
	}
	pg.Items = make([]SharedHTXProfile, 0, len(rows))
	now := s.Clock.Now()
	for _, in := range rows {
		item, ok, err := s.sharedHTX(ctx, p.TenantID, in, now)
		if err != nil {
			return SharedHTXPage{}, err
		}
		if ok {
			pg.Items = append(pg.Items, item)
		}
	}
	return pg, nil
}

// sharedHTX đọc một cấp quyền: trong MỘT giao dịch ở tenant bên cấp (bằng chứng H4), kiểm phía bên cấp (dòng
// share_grant cùng mã, đúng bên nhận, loại htx_profile, có phạm vi trường — thiếu → bỏ qua, ok = false) và đọc Nút lõi;
// rồi xin hệ HTX nhóm 0 và các nhóm có hiệu lực qua port.SharedHTXData, ngữ cảnh tenant.WithGrant cùng bằng chứng.
// Trạng thái hiệu lực lấy từ CẢ hai phía.
func (s *Sharing) sharedHTX(ctx context.Context, grantee uuid.UUID, in store.Inbound, now time.Time) (SharedHTXProfile, bool, error) {
	if s.HTX == nil {
		return SharedHTXProfile{}, false, ErrDependency.WithDetail("chưa nối hồ sơ HTX dùng chung của pf/cooperative")
	}
	var out SharedHTXProfile
	var org *store.OrgState
	var g *store.Grant
	ok := false
	access := tenant.MintGrant(grantee, in.Grantor)
	err := tenant.WithTenantTx(ctx, s.DB, grantee, func(tx pgx.Tx) error {
		return tenant.Within(ctx, tx, access, func() error {
			var e error
			if g, e = store.GrantByID(ctx, tx, in.GrantID, false); e != nil {
				return e
			}
			if g == nil || g.Grantee != grantee || g.Terms == nil || g.Terms.FieldSubjectRef == nil || !slices.Contains(g.Kinds, port.KindHTXProfile) {
				return nil
			}
			ok = true
			coop := *g.Terms.FieldSubjectRef
			out = SharedHTXProfile{GrantID: g.GrantID, Grantor: in.Grantor, CooperativeRef: coop, GrantStatus: SharedGrantActive, FieldGroups: []string{}}
			switch {
			case in.Status != "active" || g.Status != "active":
				out.GrantStatus = SharedGrantRevoked
			case now.Before(g.ValidFrom) || !now.Before(g.ValidTo) || now.Before(in.ValidFrom) || !now.Before(in.ValidTo):
				out.GrantStatus = SharedGrantExpired
			}
			if out.GrantStatus == SharedGrantActive {
				out.FieldGroups = g.Terms.FieldGroups
			}
			if org, e = store.OrgByRef(ctx, tx, coop, false); e != nil {
				return e
			}
			if org != nil {
				out.CommuneCode = org.AdminUnitCode
			}
			return nil
		})
	})
	if err != nil || !ok {
		return SharedHTXProfile{}, false, err
	}
	gctx, err := tenant.WithGrant(ctx, access) // H4: chỉ bằng chứng do pf/party đúc mới đổi được sang bên cấp
	if err != nil {
		return SharedHTXProfile{}, false, err
	}
	data, err := s.HTX.SharedHTX(gctx, out.CooperativeRef, out.FieldGroups)
	if err != nil {
		return SharedHTXProfile{}, false, err
	}
	out.Confirmation, out.Profile, out.Production, out.Plots = data.Confirmation, data.Profile, data.Production, data.Plots
	if slices.Contains(out.FieldGroups, port.FieldGroupRepresentative) {
		out.Representative = s.representative(ctx, org)
	}
	pg := port.ShareGrant{ID: g.GrantID, Grantor: in.Grantor, Grantee: grantee, Kinds: g.Kinds, ValidFrom: g.ValidFrom, ValidTo: g.ValidTo,
		Access: access}
	if err := s.RecordRead(ctx, pg, port.PartnerRead{Kind: port.KindHTXProfile, Endpoint: sharedHTXEndpoint,
		Query: "grant=" + g.GrantID.String(), Items: 1}); err != nil {
		return SharedHTXProfile{}, false, err
	}
	return out, true, nil
}

// representative đọc nhãn người đại diện ở kho định danh (Display: nhãn tên, SĐT đã che). Không có người đại diện →
// nil; kho chưa nối hoặc từ chối → Unavailable (không lộ lý do).
func (s *Sharing) representative(ctx context.Context, org *store.OrgState) *KNPerson {
	if org == nil || org.RepresentativeRef == uuid.Nil {
		return nil
	}
	if s.Vault == nil {
		return &KNPerson{Unavailable: true}
	}
	d, err := s.Vault.Display(ctx, client.PurposeContact, org.RepresentativeRef)
	if err != nil {
		return &KNPerson{Unavailable: true}
	}
	return &KNPerson{Label: d.Label, MaskedPhone: d.MaskedPhone}
}
