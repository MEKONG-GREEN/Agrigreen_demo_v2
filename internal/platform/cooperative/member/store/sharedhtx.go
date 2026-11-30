package store

// Hồ sơ HTX dùng chung (NDC-SHARE-FIELD-SCOPE, #317; ADR-0061 phụ lục A): hệ HTX đọc CHỈ view do chính mình công bố
// (pf_cooperative_pub.*, vai r_cooperative tự khai consumes.publications) — view là hợp đồng chọn cột theo phụ lục A.
// Tx ở ngữ cảnh tenant bên cấp (pf/party đổi bằng tenant.WithGrant với bằng chứng của cấp quyền htx_profile đã
// kiểm); RLS của nguồn vẫn áp. Cài đặt partyport.SharedHTXData ở app/sharedhtx.go.
//
// Nhóm 0 tạm đọc v1_confirmations; khi sổ định danh HTX ở lõi (#316) gộp, nhóm 0 chuyển sang sổ đó (kèm MST và mã neo).

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	partyport "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/port"
)

// SharedConfirmationOf đọc pf_cooperative_pub.v1_confirmations (chỉ bí danh của neo đã nhận quyền có dòng).
func SharedConfirmationOf(ctx context.Context, tx pgx.Tx, coop uuid.UUID) (partyport.SharedConfirmation, error) {
	var at time.Time
	err := tx.QueryRow(ctx, `SELECT claimed_at FROM pf_cooperative_pub.v1_confirmations WHERE org_ref = $1::uuid`, coop).Scan(&at)
	if errors.Is(err, pgx.ErrNoRows) {
		return partyport.SharedConfirmation{}, nil
	}
	if err != nil {
		return partyport.SharedConfirmation{}, err
	}
	return partyport.SharedConfirmation{Confirmed: true, ClaimedAt: &at}, nil
}

// SharedProfileOf đọc nhóm 1 (v1_shared_profiles); nil khi HTX chưa có hồ sơ.
func SharedProfileOf(ctx context.Context, tx pgx.Tx, coop uuid.UUID) (*partyport.SharedProfile, error) {
	var p partyport.SharedProfile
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
	if p.AreaHa, err = parseDec(area); err != nil {
		return nil, err
	}
	if p.Lat, err = parseDec(lat); err != nil {
		return nil, err
	}
	if p.Lon, err = parseDec(lon); err != nil {
		return nil, err
	}
	return &p, nil
}

// SharedProductionOf đọc nhóm 2 (v1_shared_plot_totals + v1_shared_open_seasons); HTX không có thửa/vụ → số 0,
// danh sách rỗng.
func SharedProductionOf(ctx context.Context, tx pgx.Tx, coop uuid.UUID) (partyport.SharedProduction, error) {
	out := partyport.SharedProduction{Seasons: []partyport.SharedSeason{}}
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
		var s partyport.SharedSeason
		var sum string
		var exp, act *string
		if err := rows.Scan(&s.SeasonCode, &s.SeasonYear, &s.VarietyCode, &s.Seasons, &sum, &s.FirstSowingDate, &s.LastExpectedHarvestOn,
			&exp, &act, &s.SOPSteps, &s.SOPDone); err != nil {
			return out, err
		}
		if s.AreaHa, err = decimal.NewFromString(sum); err != nil {
			return out, err
		}
		if s.ExpectedKg, err = parseDec(exp); err != nil {
			return out, err
		}
		if s.ActualKg, err = parseDec(act); err != nil {
			return out, err
		}
		out.Seasons = append(out.Seasons, s)
	}
	return out, rows.Err()
}

// SharedPlotsOf đọc nhóm 3 "plots" (v1_plots) theo plot_ref.
func SharedPlotsOf(ctx context.Context, tx pgx.Tx, coop uuid.UUID) ([]partyport.SharedPlot, error) {
	rows, err := tx.Query(ctx, `SELECT plot_ref, commune_code, status, area_ha::text FROM pf_cooperative_pub.v1_plots
	   WHERE cooperative_ref = $1::uuid ORDER BY plot_ref`, coop)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []partyport.SharedPlot{}
	for rows.Next() {
		var p partyport.SharedPlot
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
