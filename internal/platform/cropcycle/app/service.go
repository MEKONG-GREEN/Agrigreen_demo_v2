// Package app: use case của pf/cropcycle (hệ MKG) — từ NDC-MKG-VALVE-BILATERAL (#330) chỉ còn LỊCH SỬ van thu gom MKG ↔ HTX
// (collection_*, pf 000040) chỉ đọc và đồng bộ chiều xuống của lịch sử đó. Lịch gom, bảng kê, phản hồi và sản phẩm dữ
// liệu collection_volume ở sổ song phương của lõi (pf/apiclient). Vụ, nhật ký, SOP, sản lượng ở pf/cooperative (W3.3).
// Giao dịch mở ở đây (tenant.WithTenantTx); vai kiểm bằng authz.Require:
//   - platform_admin: toàn tenant;
//   - coop_manager: HTX của mình (Principal.OrgRef);
//   - cán bộ KN (kn_officer, kn_province_admin, kn_national_admin): CHỈ ĐỌC lịch gom theo phạm vi xã (ADR-0009).
package app

import (
	"context"
	"net/http"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/cropcycle/port"
	partyport "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/port"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/authz"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/clock"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/problem"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/tenant"
)

// ErrDependency: phụ thuộc chưa nối (bộ tính phạm vi của cán bộ KN).
var ErrDependency = problem.New(http.StatusServiceUnavailable, "cropcycle.dependency_unavailable", "Dịch vụ phụ thuộc chưa sẵn sàng")

// Vai cán bộ khuyến nông (chỉ đọc theo phạm vi xã).
var knRoles = []string{partyport.RoleKNOfficer, partyport.RoleKNProvinceAdmin, partyport.RoleKNNationalAdmin}

// Service là use case của pf/cropcycle (lịch sử van thu gom, chỉ đọc).
type Service struct {
	DB    tenant.Beginner // pool, giao dịch chạy dưới r_cropcycle (db.ForModule)
	Clock clock.Clock
	Scope partyport.ScopeResolver // phạm vi cán bộ KN; thiếu → vai KN nhận 503
}

func (s *Service) inTx(ctx context.Context, tid uuid.UUID, fn func(pgx.Tx) error) error {
	return tenant.WithTenantTx(ctx, s.DB, tid, fn)
}

// ---------------------------------------------------------------------------
// Quyền và phạm vi
// ---------------------------------------------------------------------------

type accessKind int

const (
	accAll accessKind = iota + 1
	accCoop
	accKN
)

type access struct {
	p    authz.Principal
	kind accessKind
	sc   authz.Scope
}

// access tính quyền của người gọi có một trong roles.
func (s *Service) access(ctx context.Context, roles ...string) (access, error) {
	p, err := authz.Require(ctx, roles...)
	if err != nil {
		return access{}, err
	}
	has := func(r string) bool { return p.Has(r) && slices.Contains(roles, r) }
	switch {
	case has(authz.RolePlatformAdmin):
		return access{p: p, kind: accAll, sc: authz.Scope{All: true}}, nil
	case has(port.RoleCoopManager):
		return access{p: p, kind: accCoop}, nil
	}
	for _, r := range knRoles {
		if has(r) {
			if s.Scope == nil {
				return access{}, ErrDependency.WithDetail("chưa nối bộ tính phạm vi (pf/party)")
			}
			sc, err := s.Scope.Scope(ctx)
			if err != nil {
				return access{}, err
			}
			return access{p: p, kind: accKN, sc: sc}, nil
		}
	}
	return access{}, problem.Forbidden
}

// Page là một trang kết quả có cursor.
type Page[T any] struct {
	Items []T
	Next  *uuid.UUID
}

func clampLimit(n int) int {
	if n <= 0 || n > 200 {
		return 50
	}
	return n
}

// sees cho biết người gọi đọc được bản ghi thuộc xã/HTX này.
func (a access) sees(commune string, coop uuid.UUID) bool {
	switch a.kind {
	case accAll:
		return true
	case accCoop:
		return a.p.OrgRef != uuid.Nil && coop == a.p.OrgRef
	case accKN:
		return a.sc.Allows(commune)
	}
	return false
}
