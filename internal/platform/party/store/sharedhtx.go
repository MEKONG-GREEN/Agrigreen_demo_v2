package store

// Hợp đồng đọc hồ sơ HTX của bên nhận (NDC-SHARE-FIELD-SCOPE, #317): đọc CHỈ view do hệ HTX công bố
// (pf_cooperative_pub.*, vai r_party là thành viên r_cooperative_pub qua consumes.publications) — lõi không đọc bảng
// pf_coop (ADR-0061 bổ sung 30/11). Tx PHẢI ở ngữ cảnh tenant bên cấp (app/ đổi bằng tenant.Within với bằng chứng của
// cấp quyền htx_profile đã kiểm); RLS của nguồn vẫn áp.
//
// Nhóm 0 tạm đọc v1_confirmations; khi sổ định danh HTX ở lõi (#316) gộp, SharedConfirmationOf chuyển sang sổ đó
// (kèm MST và mã neo).

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// SharedConfirmation là trạng thái nhận quyền của Nút HTX (nhóm 0).
type SharedConfirmation struct {
	Confirmed bool
	ClaimedAt *time.Time
}

// SharedConfirmationOf đọc pf_cooperative_pub.v1_confirmations (chỉ bí danh của neo đã nhận quyền có dòng).
func SharedConfirmationOf(ctx context.Context, tx pgx.Tx, coop uuid.UUID) (SharedConfirmation, error) {
	var at time.Time
	err := tx.QueryRow(ctx, `SELECT claimed_at FROM pf_cooperative_pub.v1_confirmations WHERE org_ref = $1::uuid`, coop).Scan(&at)
	if errors.Is(err, pgx.ErrNoRows) {
		return SharedConfirmation{}, nil
	}
	if err != nil {
		return SharedConfirmation{}, err
	}
	return SharedConfirmation{Confirmed: true, ClaimedAt: &at}, nil
}

// SharedProfile là nhóm 1 (v1_shared_profiles).
type SharedProfile struct {
	HeadOffice       *string
	EstablishedOn    *time.Time
	AreaHa, Lat, Lon *decimal.Decimal
	MemberHouseholds int64
	UpdatedAt        time.Time
}

func optDec(s *string) (*decimal.Decimal, error) {
	if s == nil {
		return nil, nil
	}
	d, err := decimal.NewFromString(*s)
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// SharedProfileOf đọc nhóm 1; nil khi HTX chưa có hồ sơ.
func SharedProfileOf(ctx context.Context, tx pgx.Tx, coop uuid.UUID) (*SharedProfile, error) {
	var p SharedProfile
	var area, lat, lon *string
	err := tx.QueryRow(ctx, `SELECT head_office, established_on, area_ha::text, lat::text, lon::text, member_households, updated_at
	    FROM pf_cooperative_pub.v1_shared_profiles WHERE org_ref = $1::uuid`, coop).
		Scan(&p.HeadOffice, &p.EstablishedOn, &area, &lat, &lon, &p.MemberHouseholds, &p.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if p.AreaHa, err = optDec(area); err != nil {
		return nil, err
	}
	if p.Lat, err = optDec(lat); err != nil {
		return nil, err
	}
	if p.Lon, err = optDec(lon); err != nil {
		return nil, err
	}
	return &p, nil
}

// SharedSeason là một dòng vụ đang mở gộp theo vụ × năm × giống (nhóm 2).
type SharedSeason struct {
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

// SharedProduction là nhóm 2 (v1_shared_plot_totals + v1_shared_open_seasons).
type SharedProduction struct {
	PlotCount  int64
	PlotAreaHa decimal.Decimal
	Seasons    []SharedSeason
}

// SharedProductionOf đọc nhóm 2; HTX không có thửa/vụ → số 0, danh sách rỗng.
func SharedProductionOf(ctx context.Context, tx pgx.Tx, coop uuid.UUID) (SharedProduction, error) {
	out := SharedProduction{Seasons: []SharedSeason{}}
	var area string
	err := tx.QueryRow(ctx, `SELECT plot_count, plot_area_ha::text FROM pf_cooperative_pub.v1_shared_plot_totals
	   WHERE cooperative_ref = $1::uuid`, coop).Scan(&out.PlotCount, &area)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return out, err
	default:
		if out.PlotAreaHa, err = decimal.NewFromString(area); err != nil {
			return out, err
		}
	}
	rows, err := tx.Query(ctx, `SELECT season_code, season_year, variety_code, seasons, area_ha::text, first_sowing_date,
	    last_expected_harvest_date, expected_kg::text, actual_kg::text, sop_steps, sop_steps_done
	  FROM pf_cooperative_pub.v1_shared_open_seasons WHERE cooperative_ref = $1::uuid
	 ORDER BY season_year, season_code, variety_code`, coop)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var s SharedSeason
		var sum string
		var exp, act *string
		if err := rows.Scan(&s.SeasonCode, &s.SeasonYear, &s.VarietyCode, &s.Seasons, &sum, &s.FirstSowingDate, &s.LastExpectedHarvestOn,
			&exp, &act, &s.SOPSteps, &s.SOPDone); err != nil {
			return out, err
		}
		if s.AreaHa, err = decimal.NewFromString(sum); err != nil {
			return out, err
		}
		if s.ExpectedKg, err = optDec(exp); err != nil {
			return out, err
		}
		if s.ActualKg, err = optDec(act); err != nil {
			return out, err
		}
		out.Seasons = append(out.Seasons, s)
	}
	return out, rows.Err()
}

// SharedPlot là một thửa của HTX (nhóm 3 "plots", v1_plots) — không hình học, không hộ.
type SharedPlot struct {
	Ref         uuid.UUID
	CommuneCode string
	Status      string
	AreaHa      decimal.Decimal
}

// SharedPlotsOf đọc nhóm 3 "plots" theo plot_ref.
func SharedPlotsOf(ctx context.Context, tx pgx.Tx, coop uuid.UUID) ([]SharedPlot, error) {
	rows, err := tx.Query(ctx, `SELECT plot_ref, commune_code, status, area_ha::text FROM pf_cooperative_pub.v1_plots
	   WHERE cooperative_ref = $1::uuid ORDER BY plot_ref`, coop)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SharedPlot{}
	for rows.Next() {
		var p SharedPlot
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
