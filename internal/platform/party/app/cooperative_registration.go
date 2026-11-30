package app

import (
	"context"
	"slices"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/domain"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/port"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/authz"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/problem"
	"github.com/google/uuid"
)

// RegisterCooperative là đường nội bộ cho D2; POST tổ chức chung không tạo HTX.
// Khóa ổn định giữ cơ chế hoàn tất hồ sơ hai bước khi gửi lại (coop.go).
// Tài khoản dịch vụ bộ nối App KN (port.RoleAnchorSync, #316) và MKG (port.RoleMKGAnchorSync, #329) chỉ tạo được Nút HTX
// không kèm người đại diện — kiểm như CreateOrg nhưng không qua vai quản trị nên không mở API sổ tổ chức nào khác. Phạm vi:
// App KN trong org_ref của token; MKG cả tenant (như Nút MKG, scopeFor), không gắn Nút.
func (r *Registry) RegisterCooperative(ctx context.Context, in port.CooperativeRegistration) (uuid.UUID, error) {
	p, err := authz.Require(ctx, append([]string{port.RoleAnchorSync, port.RoleMKGAnchorSync}, orgNodeRoles...)...)
	if err != nil {
		return uuid.Nil, err
	}
	if !slices.ContainsFunc(orgNodeRoles, p.Has) && (in.Representative != nil || in.RepresentativeRef != uuid.Nil) {
		return uuid.Nil, problem.Forbidden.WithDetail("tài khoản dịch vụ không gửi người đại diện HTX")
	}
	profile := &domain.CooperativeProfile{TaxCode: in.TaxCode, AreaHa: in.AreaHa, EstablishedOn: in.EstablishedOn, Address: in.Address}
	if in.Lat != nil && in.Lon != nil {
		profile.Location = &domain.Point{Lat: *in.Lat, Lon: *in.Lon}
	}
	req := CreateOrgInput{Kind: port.OrgCooperative, Name: in.Name, AdminUnitCode: in.CommuneCode,
		ParentRef: in.ParentRef, IdemKey: in.IdemKey, Cooperative: profile, UniqueName: true, RepresentativeRef: in.RepresentativeRef}
	if in.Representative != nil {
		req.Representative = &Representative{FullName: in.Representative.FullName, Phone: in.Representative.Phone}
	}
	tenantWide := p.Has(port.RoleMKGAnchorSync) && !p.Has(port.RoleAnchorSync) && !slices.ContainsFunc(orgNodeRoles, p.Has)
	out, err := r.createOrg(ctx, p, req, func(unit string) error {
		if tenantWide {
			return nil
		}
		return r.requireWriteScope(ctx, p, unit)
	})
	return out.Org.Ref, err
}

var _ port.CooperativeRegistrar = (*Registry)(nil)
