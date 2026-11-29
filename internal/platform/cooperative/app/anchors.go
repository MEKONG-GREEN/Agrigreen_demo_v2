package app

// Hệ HTX đọc sổ neo HTX ở lõi chung (#316; ADR-0052, ADR-0061 bổ sung 30/11) qua hợp đồng pf_party_pub.v1_htx_anchor_aliases
// — không đọc bảng của lõi, không ghi sổ neo:
//   - Confirmed / ConfirmedAt: trạng thái xác nhận theo Nút (đường đọc cấp báo cáo, cổng port.HTXConfirmations);
//   - CurrentOrg: phân giải bí danh khi đồng bộ ngoại tuyến (bản ghi tạo dưới Nút tạm trước khi nhận quyền);
//   - DataCounts: số dòng dữ liệu của hệ HTX gắn một Nút cho báo cáo nhận quyền của lõi (cài đặt partyport.HTXData).
// Mọi truy vấn chạy dưới vai r_cooperative của module (R-05), tenant của context.

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	partyport "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/port"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/tenant"
)

// Anchors là phía đọc sổ neo của hệ HTX.
type Anchors struct {
	DB tenant.Beginner // đã bọc vai r_cooperative
}

var _ partyport.HTXData = Anchors{}

// Confirmed trả trạng thái đã xác nhận theo Nút trong tenant của context (không kiểm vai — bên gọi đã kiểm).
func (a Anchors) Confirmed(ctx context.Context, orgs []uuid.UUID) (map[uuid.UUID]bool, error) {
	return a.confirmed(ctx, orgs, nil)
}

// ConfirmedAt trả trạng thái xác nhận tại mốc báo cáo at: nhận quyền sau mốc không đổi trạng thái quá khứ.
func (a Anchors) ConfirmedAt(ctx context.Context, orgs []uuid.UUID, at time.Time) (map[uuid.UUID]bool, error) {
	return a.confirmed(ctx, orgs, &at)
}

func (a Anchors) confirmed(ctx context.Context, orgs []uuid.UUID, at *time.Time) (map[uuid.UUID]bool, error) {
	out := make(map[uuid.UUID]bool, len(orgs))
	for _, o := range orgs {
		out[o] = false
	}
	if len(orgs) == 0 {
		return out, nil
	}
	strs := make([]string, len(orgs))
	for i, o := range orgs {
		strs[i] = o.String()
	}
	err := tenant.FromCtxTx(ctx, a.DB, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT org_ref FROM pf_party_pub.v1_htx_anchor_aliases
		  WHERE org_ref = ANY($1::text[]::uuid[]) AND status = 'claimed' AND ($2::timestamptz IS NULL OR claimed_at <= $2::timestamptz)`,
			strs, at)
		if err != nil {
			return err
		}
		refs, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		for _, r := range refs {
			out[r] = true
		}
		return err
	})
	return out, err
}

// CurrentOrg phân giải Nút qua bí danh: Nút thuộc neo → Nút hiện hành của neo; không thuộc neo → chính nó.
func (a Anchors) CurrentOrg(ctx context.Context, tid, org uuid.UUID) (uuid.UUID, error) {
	cur := org
	err := tenant.WithTenantTx(ctx, a.DB, tid, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT anchor_org_ref FROM pf_party_pub.v1_htx_anchor_aliases WHERE org_ref = $1`, org).Scan(&cur)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	})
	return cur, err
}

// DataCounts đếm dòng dữ liệu của hệ HTX gắn Nút (bảng hiện tại/chiếu — sổ không bị đụng), tenant của context.
func (a Anchors) DataCounts(ctx context.Context, org uuid.UUID) (partyport.HTXDataCounts, error) {
	var d partyport.HTXDataCounts
	err := tenant.FromCtxTx(ctx, a.DB, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT
		    (SELECT count(*) FROM pf_coop.plot WHERE cooperative_ref = $1),
		    (SELECT count(*) FROM pf_coop.household_membership WHERE org_ref = $1),
		    (SELECT count(*) FROM pf_coop.season_current WHERE cooperative_ref = $1),
		    (SELECT count(*) FROM pf_coop.farm_log_current WHERE cooperative_ref = $1),
		    (SELECT count(*) FROM pf_coop.coop_season_area WHERE cooperative_ref = $1)`, org).
			Scan(&d.Plots, &d.Memberships, &d.Seasons, &d.FarmLogs, &d.SeasonAreas)
	})
	return d, err
}
