package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/contracts/dataproduct"
	bilateralapp "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/apiclient/bilateral/app"
	apiclientport "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/apiclient/port"
	partyport "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/port"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/clock"
	shareddb "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/db"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/dbadmin"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/ids"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/pgtest"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/tenant"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/migrations"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Run(m)) }

// fakeFacts thay cổng dữ kiện của hệ HTX (apiclientport.CollectionFacts): thửa và vụ trong bộ nhớ, tenant bắt buộc.
type fakeFacts struct {
	mu      sync.Mutex
	plots   map[uuid.UUID]apiclientport.PlotFact
	seasons map[uuid.UUID]apiclientport.SeasonCode
}

func (f *fakeFacts) PlotFacts(ctx context.Context, refs []uuid.UUID) (map[uuid.UUID]apiclientport.PlotFact, error) {
	if _, err := tenant.FromContext(ctx); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[uuid.UUID]apiclientport.PlotFact{}
	for _, r := range refs {
		if p, ok := f.plots[r]; ok {
			out[r] = p
		}
	}
	return out, nil
}

func (f *fakeFacts) SeasonCodes(ctx context.Context, refs []uuid.UUID) (map[uuid.UUID]apiclientport.SeasonCode, error) {
	if _, err := tenant.FromContext(ctx); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[uuid.UUID]apiclientport.SeasonCode{}
	for _, r := range refs {
		if s, ok := f.seasons[r]; ok {
			out[r] = s
		}
	}
	return out, nil
}

func (f *fakeFacts) SeasonProgress(context.Context, time.Time) ([]apiclientport.SeasonProgressFact, error) {
	return nil, nil
}

// fakeUnits: mọi xã 311xx thuộc tỉnh 92 (sau sắp xếp 2025 chỉ tỉnh → xã).
type fakeUnits struct{}

func (fakeUnits) Get(ctx context.Context, code string, _ time.Time) (partyport.AdminUnit, error) {
	if _, err := tenant.FromContext(ctx); err != nil {
		return partyport.AdminUnit{}, err
	}
	switch {
	case code == "92":
		return partyport.AdminUnit{Code: "92", Level: partyport.LevelProvince}, nil
	case strings.HasPrefix(code, "311"):
		return partyport.AdminUnit{Code: code, Level: partyport.LevelCommune, ParentCode: "92"}, nil
	}
	return partyport.AdminUnit{}, partyport.ErrUnitNotFound
}
func (fakeUnits) Descendants(context.Context, string, time.Time) ([]string, error) { return nil, nil }
func (fakeUnits) Current(context.Context, string, time.Time) ([]string, error)     { return nil, nil }

type ledgerEnv struct {
	t      *testing.T
	db     tenant.Beginner // app_platform dưới r_apiclient (như api-platform)
	ledger bilateralapp.Ledger
	htx    bilateralapp.HTX
	owner  uuid.UUID // tenant chủ của các HTX
	mkg    uuid.UUID // tenant đối tác
	facts  *fakeFacts
}

func newLedgerEnv(t *testing.T) *ledgerEnv {
	pg := pgtest.Get(t)
	db := shareddb.ForModule(pg.Pool(t, migrations.PF, dbadmin.AppPlatform), shareddb.Module("pf/apiclient"))
	clk := clock.System{}
	return &ledgerEnv{t: t, db: db, ledger: bilateralapp.Ledger{DB: db, Clock: clk}, htx: bilateralapp.HTX{DB: db, Clock: clk},
		owner: ids.New(), mkg: ids.New(), facts: &fakeFacts{plots: map[uuid.UUID]apiclientport.PlotFact{}, seasons: map[uuid.UUID]apiclientport.SeasonCode{}}}
}

func (e *ledgerEnv) party(node uuid.UUID) apiclientport.HTXParty {
	return apiclientport.HTXParty{Tenant: e.owner, Node: node, Actor: ids.New()}
}

// statement gửi một roll_count_statement bên a (như cổng tích hợp) cho thửa plot của HTX htx.
func (e *ledgerEnv) statement(htx, plot uuid.UUID, season *uuid.UUID, ref uuid.UUID, rev, rolls int, day string) {
	e.t.Helper()
	var s any
	if season != nil {
		s = season.String()
	}
	raw, _ := json.Marshal(map[string]any{"statement_ref": ref.String(), "schedule_ref": nil, "htx_ref": htx.String(), "plot_ref": plot.String(),
		"season_ref": s, "collected_on": day, "rolls": rolls, "revision": rev})
	if err := e.ledger.AppendCounterparty(context.Background(), e.mkg, apiclientport.BilateralSubmission{Contract: "roll_count_statement",
		ContractVersion: 1, HTXRef: htx, Payload: raw, Channel: apiclientport.ChannelAPI, ClientID: ids.New(), BatchID: ids.New()}); err != nil {
		e.t.Fatalf("gửi bảng kê: %v", err)
	}
}

// G5 D-01 trên sổ song phương ở lõi (NDC-MKG-VALVE-BILATERAL #330): collection_volume tính ở pf/apiclient từ
// roll_count_statement BẢN HIỆN HÀNH của sổ + dữ kiện thửa/vụ của hệ HTX. Ô xã × vụ × tháng chỉ khi ≥ k nông hộ phân biệt;
// ô dưới k và ô ẩn bổ sung (publicdata.kanon.v1) KHÔNG BAO GIỜ trả; bộ lọc không đổi việc ẩn; phần tử chỉ có trường hợp
// đồng; tenant khác → rỗng. Nhánh đọc tổng hợp của chính sách chỉ mở roll_count_statement của tenant chủ.
func TestCollectionVolumeFromBilateralLedger_NDC330(t *testing.T) {
	e := newLedgerEnv(t)
	ctx := context.Background()
	coopA, coopB := ids.New(), ids.New()
	for _, n := range []uuid.UUID{coopA, coopB} {
		if _, err := e.htx.EstablishPair(ctx, e.party(n), e.mkg); err != nil {
			t.Fatalf("HTX lập cặp: %v", err)
		}
	}
	area := decimal.RequireFromString("1.5000")
	season := ids.New()
	e.facts.seasons[season] = apiclientport.SeasonCode{SeasonCode: "DX", SeasonYear: 2026}
	type pl struct {
		ref, coop uuid.UUID
		rolls     int
	}
	var all []pl
	add := func(n int, commune string, coop uuid.UUID, rolls int) {
		for range n {
			ref := ids.New()
			e.facts.plots[ref] = apiclientport.PlotFact{Ref: ref, CommuneCode: commune, HouseholdRef: ids.New(), AreaHa: area}
			all = append(all, pl{ref, coop, rolls})
		}
	}
	// 31117: 4 nông hộ (≥ k = 3) · 31121: 3 nông hộ (= k, nhỏ nhất của hàng → ẩn bổ sung) · 31120: 2 nông hộ (< k).
	add(4, "31117", coopA, 10)
	add(3, "31121", coopA, 7)
	add(2, "31120", coopB, 5)
	for i, p := range all {
		ref := ids.New()
		if i == 0 {
			// Bản bù: revision 2 thay revision 1 (46 → 10 cuộn) — chỉ bản hiện hành vào ô.
			e.statement(p.coop, p.ref, &season, ref, 1, 46, "2026-09-28")
			e.statement(p.coop, p.ref, &season, ref, 2, p.rolls, "2026-09-28")
			continue
		}
		e.statement(p.coop, p.ref, &season, ref, 1, p.rolls, "2026-09-28")
	}
	e.statement(coopA, all[0].ref, nil, ids.New(), 1, 99, "2026-09-28") // chưa gắn vụ: không thuộc ô nào

	src := &bilateralapp.Collection{DB: e.db, Clock: clock.System{}, Facts: e.facts, Units: fakeUnits{}}
	q := apiclientport.CollectionQuery{DataTenant: e.owner, K: 3}
	pg, err := src.CollectionCells(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if len(pg.Items) != 1 || pg.Suppressed != 2 || pg.Next != "" {
		t.Fatalf("một ô công bố, hai ô ẩn (sơ cấp + bổ sung): %+v", pg)
	}
	it := pg.Items[0]
	if it.CommuneCode != "31117" || it.ProvinceCode != "92" || it.SeasonCode != "2026-DX" || it.PeriodMonth != "2026-09" ||
		it.RollsCollected != 40 || it.AreaHaCollected != "6.00" || it.KApplied != 3 {
		t.Fatalf("ô 31117 (bản hiện hành): %+v", it)
	}
	p, err := dataproduct.Get(apiclientport.ProductCollectionVolume)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(it)
	if err := p.Validate(raw); err != nil {
		t.Fatalf("phần tử ngoài hợp đồng: %v %s", err, raw)
	}
	for _, banned := range []string{all[0].ref.String(), coopA.String(), "household", "plot", "cooperative", "31120", "31121"} {
		if strings.Contains(string(raw), banned) {
			t.Fatalf("phần tử không được có %q: %s", banned, raw)
		}
	}
	if pg10, err := src.CollectionCells(ctx, apiclientport.CollectionQuery{DataTenant: e.owner, K: 10}); err != nil || len(pg10.Items) != 0 || pg10.Suppressed != 3 {
		t.Fatalf("k = 10: %+v %v", pg10, err)
	}
	for name, fq := range map[string]apiclientport.CollectionQuery{
		"cùng vụ": {DataTenant: e.owner, K: 3, SeasonCode: "2026-DX"}, "tháng 09": {DataTenant: e.owner, K: 3, FromMonth: "2026-09", ToMonth: "2026-09"},
		"tỉnh 92": {DataTenant: e.owner, K: 3, ProvinceCode: "92"}, "giới hạn1": {DataTenant: e.owner, K: 3, Limit: 1},
	} {
		got, err := src.CollectionCells(ctx, fq)
		if err != nil || len(got.Items) != 1 || got.Items[0].CommuneCode != "31117" || got.Suppressed != 2 || got.Next != "" {
			t.Fatalf("%s: %+v %v", name, got, err)
		}
	}
	// Cách ly tenant: tenant đối tác (MKG) và tenant lạ không có ô.
	for _, tid := range []uuid.UUID{e.mkg, ids.New()} {
		if got, err := src.CollectionCells(ctx, apiclientport.CollectionQuery{DataTenant: tid, K: 3}); err != nil || len(got.Items) != 0 || got.Suppressed != 0 {
			t.Fatalf("tenant %s: %+v %v", tid, got, err)
		}
	}
	// Nguồn ô thô của feed: cùng phép gộp (3 ô chưa ẩn).
	cells, err := src.AggregateCells(ctx, apiclientport.FeedCollectionVolume, e.owner, time.Time{})
	if err != nil || len(cells) != 3 {
		t.Fatalf("ô thô collection_volume_by_commune: %d %v", len(cells), err)
	}
	// Thiếu dữ kiện HTX → 503.
	if _, err := (&bilateralapp.Collection{DB: e.db, Clock: clock.System{}, Units: fakeUnits{}}).CollectionCells(ctx, q); err == nil ||
		!strings.Contains(err.Error(), "apiclient.collection_source_unavailable") {
		t.Fatalf("thiếu dữ kiện HTX → 503: %v", err)
	}

	// Nhánh đọc tổng hợp của chính sách: tenant chủ không Nút chỉ thấy roll_count_statement khi đặt cờ; không cờ → 0.
	if _, _, err := e.htx.Confirm(ctx, e.party(coopB), confirmation(all[7].ref, coopB, 5)); err == nil {
		t.Fatal("xác nhận trỏ bảng kê không có phải lỗi")
	}
	for _, c := range []struct {
		flag string
		want string
	}{{"", "0/0"}, {"aggregate", fmt.Sprintf("%d/%d", len(all)+2, len(all)+2)}} {
		var n, rcs int
		if err := tenant.WithTenantTx(ctx, e.db, e.owner, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SELECT set_config('app.bilateral_read', $1, true)`, c.flag); err != nil {
				return err
			}
			return tx.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE contract = 'roll_count_statement') FROM pf_apiclient.bilateral_record`).Scan(&n, &rcs)
		}); err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprintf("%d/%d", n, rcs); got != c.want {
			t.Fatalf("cờ %q: thấy %s dòng (tổng/roll_count_statement), muốn %s", c.flag, got, c.want)
		}
	}
}

func confirmation(plot, htx uuid.UUID, rolls int) []byte {
	raw, _ := json.Marshal(map[string]any{"confirmation_ref": ids.New().String(), "statement_ref": ids.New().String(), "statement_revision": 1,
		"htx_ref": htx.String(), "plot_ref": plot.String(), "mkg_rolls": rolls, "outcome": "confirmed", "htx_rolls": nil, "reason": nil,
		"responded_at": "2026-09-28T17:00:00+07:00", "supersedes_confirmation_ref": nil})
	return raw
}
