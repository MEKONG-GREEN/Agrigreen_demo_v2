package handler_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/cooperative/plot/app"
	metricsport "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/metrics/port"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/clock"
	shareddb "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/db"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/pgtest"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/tenant"
)

// pf/metrics geo.plots_digitised: thửa đã số hoá như hệ biết trước cutoff — thửa tạo
// và ngừng dùng ghi nhận sau cutoff không đổi giá trị. Hình học as-of theo id dòng sổ
// (GIS US-REPLAY-01, geometry_ref). NDC-CORE-DECOUPLE (#322): nguồn do hệ HTX cài trên view nó công bố
// (pf_cooperative_pub) là nguồn pf/metrics dùng (gốc lắp ráp nối) — không còn nguồn _pub của lõi để đối chứng.
func TestMetricsPlotsDigitisedAsOf(t *testing.T) {
	f := newFixture(t)
	nat := f.national()
	ctx := context.Background()
	src := f.mod.LayerGeometry().(app.MetricsSource)
	now := func() time.Time {
		var x time.Time
		if err := f.pool.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&x); err != nil {
			t.Fatal(err)
		}
		return x
	}
	day := clock.BusinessDate(time.Now())
	val := func(at time.Time, units ...string) string {
		t.Helper()
		v, err := src.AsOfAt(ctx, "geo.plots_digitised", day, at, metricsport.Scope{TenantID: f.tenant, Units: units})
		if err != nil {
			t.Fatal(err)
		}
		return v.Value.String()
	}
	p1, _ := nat.createPlot("31117", f.coopA, rect(0, 0, 60, 60))
	cut := now()
	nat.createPlot("31120", uuid.Nil, rect(200, 0, 260, 60))
	r := nat.appDo(http.MethodPost, "/v1/plots/"+p1.String()+"/retire", map[string]any{"reason": "Thửa đã chuyển đổi sang đất ở"})
	expect(t, r, http.StatusOK, "ngừng dùng")
	late := now().Add(time.Second)

	if got := val(cut); got != "1" {
		t.Fatalf("tại cutoff: %s", got)
	}
	if got := val(late); got != "1" {
		t.Fatalf("sau: thửa 1 ngừng dùng, thửa 2 mới → 1, nhận %s", got)
	}
	if got := val(late, "31117"); got != "0" {
		t.Fatalf("xã 31117 sau ngừng dùng: %s", got)
	}
	if got := val(cut, "31117"); got != "1" {
		t.Fatalf("xã 31117 tại cutoff: %s", got)
	}
	// #336: bản sao đã phát lại tới cutoff → AsOfAt, Scopes đọc bản sao; chưa → primary. Giá trị như nguồn không nối bản sao.
	wantScopes, err := src.Scopes(ctx, "geo.plots_digitised", day, f.tenant)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		replay  time.Time
		replica bool
	}{{time.Now().Add(72 * time.Hour), true}, {cut.Add(-time.Hour), false}} {
		sb := &pgtest.Standby{DB: f.pool, Replay: c.replay}
		rs := src
		rs.Replica = shareddb.ForModule(sb, coopDB)
		v, err := rs.AsOfAt(ctx, "geo.plots_digitised", day, late, metricsport.Scope{TenantID: f.tenant})
		if err != nil || v.Value.String() != val(late) {
			t.Fatalf("bản sao (phát lại %v): giá trị %s %v, mong %s", c.replica, v.Value, err, val(late))
		}
		scopes, err := rs.Scopes(ctx, "geo.plots_digitised", day, f.tenant)
		if err != nil || fmt.Sprint(scopes) != fmt.Sprint(wantScopes) {
			t.Fatalf("bản sao (phát lại %v): phạm vi %v %v, mong %v", c.replica, scopes, err, wantScopes)
		}
		if got := sb.Reads(); (got == 2) != c.replica || (got == 0) == c.replica {
			t.Fatalf("bản sao phát lại tới cutoff = %v: %d truy vấn đọc trên bản sao", c.replica, got)
		}
	}

	var bid uuid.UUID
	if err := tenant.WithTenantTx(ctx, f.db, f.tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT current_boundary_id FROM pf_coop.plot WHERE ref = $1", p1).Scan(&bid)
	}); err != nil {
		t.Fatal(err)
	}
	ref := metricsport.GeometryRef{Kind: "plot_boundary", ID: bid}
	g, err := src.Geometries(tenant.WithID(ctx, f.tenant), []metricsport.GeometryRef{ref, {Kind: "unknown", ID: bid}})
	if err != nil || len(g) != 1 || len(g[ref]) == 0 {
		t.Fatalf("hình học: %v %v", g, err)
	}
}
