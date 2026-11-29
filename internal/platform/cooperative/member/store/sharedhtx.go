package store

// Dữ liệu một HTX cho hợp đồng đọc hồ sơ HTX của bên nhận (NDC-SHARE-FIELD-SCOPE, ADR-0061 phụ lục A): nhóm 0 (neo),
// nhóm 2 (tổng hợp sản xuất theo HTX — không household_ref/plot_ref ra khỏi câu SQL), nhóm 3 (danh sách thửa, không
// hình học, không hộ). Tx ở ngữ cảnh tenant bên cấp do app/ đặt; RLS áp như mọi đọc của r_cooperative.

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// HTXIdentity là neo của Nút HTX (nil AnchorID = chưa có neo).
type HTXIdentity struct {
	AnchorID  *uuid.UUID
	MST       *string
	Claimed   bool
	ClaimedAt *time.Time
}

// SharedIdentity đọc neo của Nút coop qua bí danh (Nút tạm hoặc Nút nhận quyền đều là bí danh của neo).
func SharedIdentity(ctx context.Context, tx pgx.Tx, coop uuid.UUID) (HTXIdentity, error) {
	var out HTXIdentity
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT a.anchor_id, a.mst, a.status = 'claimed', a.claimed_at
	    FROM pf_coop.htx_anchor_alias al JOIN pf_coop.htx_anchor a ON a.tenant_id = al.tenant_id AND a.anchor_id = al.anchor_id
	   WHERE al.org_ref = $1::uuid`, coop).Scan(&id, &out.MST, &out.Claimed, &out.ClaimedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return HTXIdentity{}, nil
	}
	if err != nil {
		return HTXIdentity{}, err
	}
	out.AnchorID = &id
	return out, nil
}

// HTXSeasonTotal là tổng hợp vụ đang mở theo vụ × năm × giống.
type HTXSeasonTotal struct {
	SeasonCode            string
	SeasonYear            int
	VarietyCode           string
	Seasons               int64
	AreaHa                decimal.Decimal
	FirstSowingDate       time.Time
	LastExpectedHarvestOn time.Time
	ExpectedKg, ActualKg  *decimal.Decimal
	SOPSteps, SOPDone     int64
}

// HTXProduction là nhóm 2.
type HTXProduction struct {
	PlotCount  int64
	PlotAreaHa decimal.Decimal
	Seasons    []HTXSeasonTotal
}

// SharedProduction tổng hợp thửa (status ≠ retired) và vụ đang mở của Nút coop. Sản lượng và tiến độ SOP lấy từ
// yield_summary của chính các vụ đó.
func SharedProduction(ctx context.Context, tx pgx.Tx, coop uuid.UUID) (HTXProduction, error) {
	var out HTXProduction
	var area string
	if err := tx.QueryRow(ctx, `SELECT count(*), coalesce(sum(area_ha), 0)::text FROM pf_coop.plot
	   WHERE cooperative_ref = $1::uuid AND status <> 'retired'`, coop).Scan(&out.PlotCount, &area); err != nil {
		return out, err
	}
	d, err := decimal.NewFromString(area)
	if err != nil {
		return out, err
	}
	out.PlotAreaHa = d
	rows, err := tx.Query(ctx, `SELECT s.season_code, s.season_year, s.variety_code, count(*), sum(s.area_ha)::text,
	    min(s.sowing_date), max(s.expected_harvest_date), sum(y.expected_kg)::text, sum(y.actual_kg)::text,
	    coalesce(sum(y.sop_steps), 0), coalesce(sum(y.sop_steps_done), 0)
	  FROM pf_coop.season_current s
	  LEFT JOIN pf_coop.yield_summary y ON y.tenant_id = s.tenant_id AND y.season_ref = s.season_ref
	 WHERE s.cooperative_ref = $1::uuid AND s.status = 'open'
	 GROUP BY s.season_code, s.season_year, s.variety_code
	 ORDER BY s.season_year, s.season_code, s.variety_code`, coop)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	out.Seasons = []HTXSeasonTotal{}
	for rows.Next() {
		var t HTXSeasonTotal
		var sum string
		var exp, act *string
		if err := rows.Scan(&t.SeasonCode, &t.SeasonYear, &t.VarietyCode, &t.Seasons, &sum, &t.FirstSowingDate, &t.LastExpectedHarvestOn,
			&exp, &act, &t.SOPSteps, &t.SOPDone); err != nil {
			return out, err
		}
		if t.AreaHa, err = decimal.NewFromString(sum); err != nil {
			return out, err
		}
		if t.ExpectedKg, err = parseDec(exp); err != nil {
			return out, err
		}
		if t.ActualKg, err = parseDec(act); err != nil {
			return out, err
		}
		out.Seasons = append(out.Seasons, t)
	}
	return out, rows.Err()
}

// HTXPlot là một thửa của HTX (không hình học, không hộ).
type HTXPlot struct {
	Ref         uuid.UUID
	CommuneCode string
	Status      string
	AreaHa      decimal.Decimal
}

// SharedPlots liệt kê thửa của Nút coop theo ref.
func SharedPlots(ctx context.Context, tx pgx.Tx, coop uuid.UUID) ([]HTXPlot, error) {
	rows, err := tx.Query(ctx, `SELECT ref, commune_code, status, area_ha::text FROM pf_coop.plot
	   WHERE cooperative_ref = $1::uuid ORDER BY ref`, coop)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HTXPlot{}
	for rows.Next() {
		var p HTXPlot
		var area string
		if err := rows.Scan(&p.Ref, &p.CommuneCode, &p.Status, &area); err != nil {
			return nil, err
		}
		if p.AreaHa, err = decimal.NewFromString(area); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
