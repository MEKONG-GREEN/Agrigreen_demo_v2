package migrations_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/cooperative"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/metrics"
	metricsport "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/metrics/port"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/clock"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/db"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/dbadmin"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/ids"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/pgtest"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/tenant"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/migrations"
)

// NDC-MKG-CROPCYCLE-PUB (#328; báo cáo #324 D-11, D-13): chỉ số cc.season_area_ha, cc.yield_t_per_ha TRƯỚC và SAU khi
// đổi nguồn khớp nhau trên cùng dữ liệu. Database dừng ở migration pf cuối trước gói (pf 20261130141505), gieo sổ vụ và
// sổ khai sản lượng ở pf_coop cho hai tenant qua hai lô (lô sau có hủy vụ, sửa vụ, sửa sản lượng, vụ mới), tính bằng
// nguồn cũ của pf/metrics (oldCCPub — truy vấn ccPub của metrics/app/pubsource.go tại dev 2aae127b, vai r_metrics trên
// pf_cropcycle_pub.*), nâng lên đầu (pf 20261201014000 chuyển hai view sang pf_cooperative_pub), rồi tính bằng nguồn
// pf/metrics dùng sau đổi: cổng hệ HTX (cooperative.Module.SeasonMetrics) nối vào metrics.Deps.Sources["pf/cropcycle"]
// như gốc lắp ráp. So giá trị, watermark, lỗi và danh sách phạm vi trên mọi tổ hợp khóa × vụ × xã × mốc cutoff.
func TestCropcycleMetricsSourceSwitch_NDC328(t *testing.T) {
	ctx := context.Background()
	pool, dsn := upgradeEnv(t, migrations.PF, 20261130141505)
	env := pgtest.Get(t)
	admin := adminPoolFor(t, env.AdminURL, dsn)
	appDSN, err := dbadmin.RoleURL(env.DirectURL, migrations.PF, suffixOf(t, dsn), dbadmin.AppPlatform)
	if err != nil {
		t.Fatal(err)
	}
	app, err := pgxpool.New(ctx, appDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)

	tenants := []uuid.UUID{ids.New(), ids.New()}
	mark := func() time.Time {
		var x time.Time
		if err := pool.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&x); err != nil {
			t.Fatal(err)
		}
		return x
	}
	cut0 := mark()
	seedSeasons(ctx, t, admin, tenants[0], 1)
	seedSeasons(ctx, t, admin, tenants[1], 3)
	cut1 := mark()
	seedSeasons(ctx, t, admin, tenants[0], 2)
	seedSeasons(ctx, t, admin, tenants[1], 4)
	cut2 := mark()

	day := clock.BusinessDate(cut2)
	keys := []metricsport.Key{"cc.season_area_ha", "cc.yield_t_per_ha", "geo.plots_digitised"}
	dims := []string{"DX-2026", "HE_THU-2025", "DX-2023", "DX-2024", "khong-hop-le"}
	units := [][]string{nil, {"31117"}, {"31120"}, {"99999"}}
	cuts := []time.Time{cut0, cut1, cut2}
	days := []clock.Date{day, {Year: 2020, Month: 1, Day: 1}}
	type result struct {
		v   metricsport.Value
		err error
	}
	type point struct {
		tid  uuid.UUID
		key  metricsport.Key
		dim  string
		unit string
		cut  int
	}
	eachPoint := func(fn func(point, metricsport.Scope)) {
		for _, tid := range tenants {
			for _, k := range keys {
				for _, dim := range dims {
					for _, u := range units {
						for i := range cuts {
							fn(point{tid, k, dim, strings.Join(u, ","), i}, metricsport.Scope{TenantID: tid, Dimension: dim, Units: u})
						}
					}
				}
			}
		}
	}

	oldSrc := oldCCPub{db: db.ForModule(app, db.Module("pf/metrics"))}
	before := map[point]result{}
	eachPoint(func(p point, sc metricsport.Scope) {
		v, err := oldSrc.AsOfAt(ctx, p.key, day, cuts[p.cut], sc)
		before[p] = result{v, err}
	})
	beforeScopes := map[string][]metricsport.Scope{}
	for _, tid := range tenants {
		for _, k := range keys[:2] {
			for _, d := range days {
				sc, err := oldSrc.Scopes(ctx, k, d, tid)
				if err != nil {
					t.Fatalf("nguồn cũ Scopes %s: %v", k, err)
				}
				beforeScopes[fmt.Sprint(tid, k, d)] = sc
			}
		}
	}
	nonZero := 0
	for _, r := range before {
		if r.err == nil && !r.v.Value.IsZero() {
			nonZero++
		}
	}
	if nonZero < 20 {
		t.Fatalf("dữ liệu đại diện quá ít: %d giá trị khác 0 ở nguồn cũ", nonZero)
	}

	migrateDir(t, dsn, "pf", 0) // pf 20261201014000 (#328) và mọi migration sau

	coop := cooperative.New(app, clock.System{}, cooperative.Deps{})
	met := metrics.New(app, clock.System{}, metrics.Deps{Sources: map[string]metricsport.Source{"pf/cropcycle": coop.SeasonMetrics()}})
	src, ok := met.Service().Sources["pf/cropcycle"].(interface {
		metricsport.ScopeLister
		AsOfAt(ctx context.Context, key metricsport.Key, d clock.Date, cutoff time.Time, sc metricsport.Scope) (metricsport.Value, error)
	})
	if !ok {
		t.Fatalf("pf/metrics không có nguồn pf/cropcycle tính được với mốc tường minh: %T", met.Service().Sources["pf/cropcycle"])
	}
	compared := 0
	eachPoint(func(p point, sc metricsport.Scope) {
		v, err := src.AsOfAt(ctx, p.key, day, cuts[p.cut], sc)
		b := before[p]
		if !sameMetricErr(b.err, err) || (err == nil && !sameMetricValue(b.v, v)) {
			t.Errorf("%+v: trước %+v %v, sau %+v %v", p, b.v, b.err, v, err)
		}
		compared++
	})
	for _, tid := range tenants {
		for _, k := range keys[:2] {
			for _, d := range days {
				sc, err := src.Scopes(ctx, k, d, tid)
				if err != nil || !reflect.DeepEqual(sc, beforeScopes[fmt.Sprint(tid, k, d)]) {
					t.Errorf("Scopes %s %s %v: trước %+v, sau %+v %v", tid, k, d, beforeScopes[fmt.Sprint(tid, k, d)], sc, err)
				}
			}
		}
	}
	t.Logf("đã so %d giá trị (%d khác 0) và %d danh sách phạm vi", compared, nonZero, len(beforeScopes))

	// Tên view cũ không còn: không bên nào đọc thêm được.
	for _, v := range []string{"pf_cropcycle_pub.v1_season_event", "pf_cropcycle_pub.v1_harvest_declaration"} {
		var gone bool
		if err := admin.QueryRow(ctx, `SELECT to_regclass($1) IS NULL`, v).Scan(&gone); err != nil || !gone {
			t.Errorf("%s vẫn còn (%v)", v, err)
		}
	}
}

// seedSeasons gieo một lô sổ vụ và sổ khai sản lượng ở pf_coop (bằng tài khoản quản trị — dựng dữ liệu) cho tenant. Lô 1
// và 3: mở vụ ở hai xã, hai vụ, khai sản lượng; lô 2 và 4 (ghi sau mốc cut1): hủy/sửa vụ, sửa sản lượng, mở vụ mới.
func seedSeasons(ctx context.Context, t *testing.T, admin *pgxpool.Pool, tid uuid.UUID, batch int) {
	t.Helper()
	tx, err := admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tid.String()); err != nil {
		t.Fatal(err)
	}
	// Vụ cố định theo tenant (uuid suy từ tenant + nhãn) để lô sau ghi tiếp cùng chuỗi.
	ref := func(label string) uuid.UUID { return uuid.NewSHA1(tid, []byte(label)) }
	season := func(label, action, commune, code string, year int, area string) {
		t.Helper()
		if _, err := tx.Exec(ctx, `INSERT INTO pf_coop.season_event (id, tenant_id, stream_key, season_ref, action, plot_ref, plot_code,
		    household_ref, cooperative_ref, commune_code, season_code, season_year, variety_code, sop_template_ref, sop_version_id,
		    sop_version_no, sowing_date, expected_harvest_date, harvest_open_date, area_ha, gps_source, location_status, on_behalf,
		    channel, event_time, actor_ref, idem_key, rule_version, supersedes_id, correction_reason)
		  SELECT $1, $2, $11, $3, $4, $5, 'TH1', $5, $5, $6, $7, $8, 'OM5451', $5, $5, 1, '2026-01-05',
		         '2026-04-10', '2026-04-05', $9::numeric, 'no_device', 'missing', false, 'app', now(), $5, $10, 'test',
		         prev.id, CASE WHEN prev.id IS NOT NULL THEN 'sửa trong diễn tập #328' END
		    FROM (SELECT NULL) one LEFT JOIN LATERAL (SELECT id FROM pf_coop.season_event
		          WHERE tenant_id = $2 AND stream_key = $11 ORDER BY seq DESC LIMIT 1) prev ON true`,
			ids.New(), tid, ref(label), action, ids.New(), commune, code, year, area, ids.New().String(), "season:"+ref(label).String()); err != nil {
			t.Fatalf("season_event %s: %v", label, err)
		}
	}
	harvest := func(label, commune, code string, year int, mass, area string) {
		t.Helper()
		if _, err := tx.Exec(ctx, `INSERT INTO pf_coop.harvest_declaration (id, tenant_id, stream_key, season_ref, plot_ref,
		    cooperative_ref, commune_code, season_code, season_year, variety_code, harvest_date, mass_kg, area_ha, yield_t_per_ha,
		    anomaly_confirmed, source, gps_source, location_status, on_behalf, event_time, actor_ref, idem_key, rule_version,
		    supersedes_id, correction_reason)
		  SELECT $1, $2, $11, $3, $4, $4, $5, $6, $7, 'OM5451', '2026-04-08', $8::numeric, $9::numeric,
		         round($8::numeric / 1000 / $9::numeric, 4), false, 'app', 'no_device', 'missing', false, now(), $4, $10, 'test',
		         prev.id, CASE WHEN prev.id IS NOT NULL THEN 'sửa trong diễn tập #328' END
		    FROM (SELECT NULL) one LEFT JOIN LATERAL (SELECT id FROM pf_coop.harvest_declaration
		          WHERE tenant_id = $2 AND stream_key = $11 ORDER BY seq DESC LIMIT 1) prev ON true`,
			ids.New(), tid, ref(label), ids.New(), commune, code, year, mass, area, ids.New().String(), "harvest:"+ref(label).String()); err != nil {
			t.Fatalf("harvest_declaration %s: %v", label, err)
		}
	}
	switch batch {
	case 1:
		season("s1", "opened", "31117", "DX", 2026, "1.5")
		season("s2", "opened", "31120", "DX", 2026, "2")
		season("s3", "opened", "31117", "he_thu", 2025, "0.8")
		season("s5", "opened", "31117", "DX", 2023, "4") // ngoài cửa sổ ba năm của Scopes
		harvest("s1", "31117", "DX", 2026, "9750", "1.5")
		harvest("s3", "31117", "he_thu", 2025, "4000", "0.8")
	case 2:
		season("s2", "cancelled", "31120", "DX", 2026, "2")
		season("s4", "opened", "31120", "DX", 2026, "1")
		harvest("s1", "31117", "DX", 2026, "9000", "1.5") // bản sửa sản lượng ghi sau cut1
		harvest("s4", "31120", "DX", 2026, "5000", "1")
	case 3:
		season("t1", "opened", "31117", "DX", 2026, "3")
		harvest("t1", "31117", "DX", 2026, "18000", "3")
	case 4:
		season("t1", "corrected", "31117", "DX", 2026, "2.5")
		season("t2", "opened", "31120", "HE_THU", 2025, "1.2")
		harvest("t2", "31120", "HE_THU", 2025, "0", "1.2")
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

// oldCCPub là nguồn "pf/cropcycle" của pf/metrics TRƯỚC #328 (ccPub, metrics/app/pubsource.go tại dev 2aae127b) — giữ
// nguyên truy vấn và cách tính để đối chứng; chạy bằng vai r_metrics trên view pf_cropcycle_pub.* (chỉ có trước pf
// 20261201014000).
type oldCCPub struct{ db tenant.Beginner }

func (p oldCCPub) AsOfAt(ctx context.Context, key metricsport.Key, d clock.Date, cutoff time.Time, sc metricsport.Scope) (metricsport.Value, error) {
	v := metricsport.Value{Key: key, BusinessDate: d, Scope: sc, Cutoff: cutoff}
	if key != "cc.season_area_ha" && key != "cc.yield_t_per_ha" {
		return v, metricsport.ErrUnknownMetric
	}
	code, year, ok := metricsport.ParseSeason(sc.Dimension)
	if !ok {
		return v, metricsport.ErrNoData
	}
	var units []string
	if len(sc.Units) > 0 {
		units = sc.Units
	}
	err := tenant.WithTenantTxOptions(ctx, p.db, sc.TenantID, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var n int64
		var a, b string
		var wmID *uuid.UUID
		var wmAt *time.Time
		q := `WITH last AS (
		    SELECT DISTINCT ON (stream_key) id, recorded_at, action, area_ha, commune_code, season_code, season_year
		    FROM pf_cropcycle_pub.v1_season_event WHERE recorded_at < $1 ORDER BY stream_key, seq DESC)
		  SELECT count(*) FILTER (WHERE action <> 'cancelled'), coalesce(sum(area_ha) FILTER (WHERE action <> 'cancelled'), 0)::text, '0',
		         (array_agg(id ORDER BY recorded_at DESC, id DESC))[1], max(recorded_at)
		  FROM last WHERE upper(season_code) = $2 AND season_year = $3 AND ($4::text[] IS NULL OR commune_code = ANY($4))`
		if key == "cc.yield_t_per_ha" {
			q = `WITH last AS (
			    SELECT DISTINCT ON (stream_key) id, recorded_at, mass_kg, area_ha, commune_code, season_code, season_year
			    FROM pf_cropcycle_pub.v1_harvest_declaration WHERE recorded_at < $1 ORDER BY stream_key, seq DESC)
			  SELECT count(*), coalesce(sum(mass_kg), 0)::text, coalesce(sum(area_ha), 0)::text,
			         (array_agg(id ORDER BY recorded_at DESC, id DESC))[1], max(recorded_at)
			  FROM last WHERE upper(season_code) = $2 AND season_year = $3 AND ($4::text[] IS NULL OR commune_code = ANY($4))`
		}
		if err := tx.QueryRow(ctx, q, cutoff.UTC(), strings.ToUpper(code), year, units).Scan(&n, &a, &b, &wmID, &wmAt); err != nil {
			return err
		}
		if n == 0 {
			return metricsport.ErrNoData
		}
		x, err := decimal.NewFromString(a)
		if err != nil {
			return err
		}
		y, err := decimal.NewFromString(b)
		if err != nil {
			return err
		}
		v.Value = x
		if key == "cc.yield_t_per_ha" {
			if !y.IsPositive() {
				return metricsport.ErrNoData
			}
			v.Value = x.Div(decimal.NewFromInt(1000)).Div(y).Round(4)
		}
		if wmID != nil {
			v.Watermark.LastEventID = *wmID
		}
		if wmAt != nil {
			v.Watermark.RecordedAt = wmAt.UTC()
		}
		return nil
	})
	return v, err
}

func (p oldCCPub) Scopes(ctx context.Context, key metricsport.Key, d clock.Date, tid uuid.UUID) ([]metricsport.Scope, error) {
	view := "pf_cropcycle_pub.v1_season_event"
	if key == "cc.yield_t_per_ha" {
		view = "pf_cropcycle_pub.v1_harvest_declaration"
	}
	var out []metricsport.Scope
	err := tenant.WithTenantTxOptions(ctx, p.db, tid, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT DISTINCT upper(season_code), season_year, commune_code FROM `+view+`
		  WHERE recorded_at < $1 AND season_year >= $2 ORDER BY 1, 2, 3`, metricsport.Cutoff(d).UTC(), d.Year-2)
		if err != nil {
			return err
		}
		defer rows.Close()
		seen := map[string]bool{}
		for rows.Next() {
			var code, commune string
			var year int
			if err := rows.Scan(&code, &year, &commune); err != nil {
				return err
			}
			dim := metricsport.SeasonDimension(code, year)
			if !seen[dim] {
				seen[dim] = true
				out = append(out, metricsport.Scope{TenantID: tid, Dimension: dim})
			}
			out = append(out, metricsport.Scope{TenantID: tid, Dimension: dim, Units: []string{commune}})
		}
		return rows.Err()
	})
	return out, err
}

func sameMetricErr(a, b error) bool {
	for _, s := range []error{metricsport.ErrNoData, metricsport.ErrNotClosed, metricsport.ErrUnknownMetric} {
		if errors.Is(a, s) || errors.Is(b, s) {
			return errors.Is(a, s) && errors.Is(b, s)
		}
	}
	return (a == nil) == (b == nil)
}

func sameMetricValue(a, b metricsport.Value) bool {
	return a.Key == b.Key && a.DefinitionVersion == b.DefinitionVersion && a.BusinessDate == b.BusinessDate &&
		reflect.DeepEqual(a.Scope, b.Scope) && a.Value.String() == b.Value.String() && a.Unit == b.Unit &&
		a.Cutoff.Equal(b.Cutoff) && a.Watermark.LastEventID == b.Watermark.LastEventID &&
		a.Watermark.RecordedAt.Equal(b.Watermark.RecordedAt)
}
