package cooperative

// Dữ kiện thửa và vụ của hệ HTX cho tổng hợp thu gom ở lõi (NDC-MKG-VALVE-BILATERAL #330, báo cáo #324 D-01): hệ HTX cài
// cổng lõi apiclientport.CollectionFacts trên dữ liệu của chính nó (Plots.Facts, Seasons.Codes/Progress — pf_coop),
// gốc lắp ráp nối vào pf/apiclient. Lõi không import port hay đọc bảng của hệ HTX.

import (
	"context"
	"time"

	"github.com/google/uuid"

	apiclientport "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/apiclient/port"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/cooperative/port"
)

// CollectionFacts trả cổng dữ kiện thửa/vụ cho collection_volume và nguồn ô thô của feed tính ở lõi.
func (m *Module) CollectionFacts() apiclientport.CollectionFacts {
	return collectionFacts{plots: m.svc, seasons: m.svc}
}

type collectionFacts struct {
	plots   port.Plots
	seasons port.Seasons
}

var _ apiclientport.CollectionFacts = collectionFacts{}

func (f collectionFacts) PlotFacts(ctx context.Context, refs []uuid.UUID) (map[uuid.UUID]apiclientport.PlotFact, error) {
	ps, err := f.plots.Facts(ctx, refs)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]apiclientport.PlotFact, len(ps))
	for k, p := range ps {
		out[k] = apiclientport.PlotFact{Ref: p.Ref, CommuneCode: p.CommuneCode, HouseholdRef: p.HouseholdRef, AreaHa: p.AreaHa}
	}
	return out, nil
}

func (f collectionFacts) SeasonCodes(ctx context.Context, refs []uuid.UUID) (map[uuid.UUID]apiclientport.SeasonCode, error) {
	ks, err := f.seasons.Codes(ctx, refs)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]apiclientport.SeasonCode, len(ks))
	for k, v := range ks {
		out[k] = apiclientport.SeasonCode{SeasonCode: v.SeasonCode, SeasonYear: v.SeasonYear}
	}
	return out, nil
}

func (f collectionFacts) SeasonProgress(ctx context.Context, asOf time.Time) ([]apiclientport.SeasonProgressFact, error) {
	rs, err := f.seasons.Progress(ctx, asOf)
	if err != nil {
		return nil, err
	}
	out := make([]apiclientport.SeasonProgressFact, 0, len(rs))
	for _, r := range rs {
		out = append(out, apiclientport.SeasonProgressFact{CommuneCode: r.CommuneCode, SeasonCode: r.SeasonCode, SeasonYear: r.SeasonYear,
			HouseholdRef: r.HouseholdRef, AreaHa: r.AreaHa, Completed: r.Completed, ExpectedHarvestDate: r.ExpectedHarvestDate})
	}
	return out, nil
}
