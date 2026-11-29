package app

// partyport.SharedHTX (NDC-SHARE-FIELD-SCOPE): dữ liệu pf_coop của một HTX cho hợp đồng đọc hồ sơ HTX của bên nhận
// (GET /v1/shared/htx-profiles, pf/party). Tenant lấy từ context — pf/party đặt tenant bên cấp bằng bằng chứng của
// cấp quyền (tenant.WithGrant) và đã kiểm cấp quyền, nhóm trường trước khi gọi.

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/cooperative/member/store"
	partyport "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/port"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/tenant"
)

// SharedHTX hiện thực partyport.SharedHTX trên pool r_cooperative của Service.
type SharedHTX struct{ Svc *Service }

var _ partyport.SharedHTX = SharedHTX{}

// Identity thực hiện partyport.SharedHTX (nhóm 0).
func (h SharedHTX) Identity(ctx context.Context, coop uuid.UUID) (partyport.HTXIdentity, error) {
	var id store.HTXIdentity
	err := tenant.FromCtxTx(ctx, h.Svc.DB, func(tx pgx.Tx) error {
		var e error
		id, e = store.SharedIdentity(ctx, tx, coop)
		return e
	})
	return partyport.HTXIdentity{AnchorID: id.AnchorID, MST: id.MST, Confirmed: id.Claimed, ClaimedAt: id.ClaimedAt}, err
}

// Production thực hiện partyport.SharedHTX (nhóm 2).
func (h SharedHTX) Production(ctx context.Context, coop uuid.UUID) (partyport.HTXProduction, error) {
	var p store.HTXProduction
	if err := tenant.FromCtxTx(ctx, h.Svc.DB, func(tx pgx.Tx) error {
		var e error
		p, e = store.SharedProduction(ctx, tx, coop)
		return e
	}); err != nil {
		return partyport.HTXProduction{}, err
	}
	out := partyport.HTXProduction{PlotCount: p.PlotCount, PlotAreaHa: p.PlotAreaHa, Seasons: make([]partyport.HTXSeasonTotal, 0, len(p.Seasons))}
	for _, s := range p.Seasons {
		out.Seasons = append(out.Seasons, partyport.HTXSeasonTotal{SeasonCode: s.SeasonCode, SeasonYear: s.SeasonYear, VarietyCode: s.VarietyCode,
			Seasons: s.Seasons, AreaHa: s.AreaHa, FirstSowingDate: s.FirstSowingDate, LastExpectedHarvestOn: s.LastExpectedHarvestOn,
			ExpectedKg: s.ExpectedKg, ActualKg: s.ActualKg, SOPSteps: s.SOPSteps, SOPDone: s.SOPDone})
	}
	return out, nil
}

// Plots thực hiện partyport.SharedHTX (nhóm 3 "plots").
func (h SharedHTX) Plots(ctx context.Context, coop uuid.UUID) ([]partyport.HTXPlot, error) {
	var ps []store.HTXPlot
	if err := tenant.FromCtxTx(ctx, h.Svc.DB, func(tx pgx.Tx) error {
		var e error
		ps, e = store.SharedPlots(ctx, tx, coop)
		return e
	}); err != nil {
		return nil, err
	}
	out := make([]partyport.HTXPlot, 0, len(ps))
	for _, p := range ps {
		out = append(out, partyport.HTXPlot{Ref: p.Ref, CommuneCode: p.CommuneCode, Status: p.Status, AreaHa: p.AreaHa})
	}
	return out, nil
}
