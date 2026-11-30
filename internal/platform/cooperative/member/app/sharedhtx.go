package app

// Hồ sơ HTX dùng chung cho lõi (NDC-SHARE-FIELD-SCOPE, #317): cài đặt partyport.SharedHTXData — hệ HTX đưa dữ liệu
// xuống, lõi (pf/party) gác bằng cấp quyền htx_profile và đổi ngữ cảnh sang tenant bên cấp bằng tenant.WithGrant.

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/cooperative/member/store"
	partyport "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/port"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/tenant"
)

var _ partyport.SharedHTXData = (*Service)(nil)

// SharedHTX thực hiện partyport.SharedHTXData: nhóm 0 và các nhóm 1–3 trong groups, MỘT giao dịch ở tenant của context.
func (s *Service) SharedHTX(ctx context.Context, coop uuid.UUID, groups []string) (partyport.SharedHTX, error) {
	var out partyport.SharedHTX
	err := tenant.FromCtxTx(ctx, s.DB, func(tx pgx.Tx) error {
		var err error
		if out.Confirmation, err = store.SharedConfirmationOf(ctx, tx, coop); err != nil {
			return err
		}
		if slices.Contains(groups, partyport.FieldGroupProfile) {
			if out.Profile, err = store.SharedProfileOf(ctx, tx, coop); err != nil {
				return err
			}
			if out.Profile == nil {
				out.Profile = &partyport.SharedProfile{} // HTX chưa có hồ sơ: nhóm được cấp, trường rỗng
			}
		}
		if slices.Contains(groups, partyport.FieldGroupProduction) {
			p, err := store.SharedProductionOf(ctx, tx, coop)
			if err != nil {
				return err
			}
			out.Production = &p
		}
		if slices.Contains(groups, partyport.FieldGroupPlots) {
			if out.Plots, err = store.SharedPlotsOf(ctx, tx, coop); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return partyport.SharedHTX{}, err
	}
	return out, nil
}
