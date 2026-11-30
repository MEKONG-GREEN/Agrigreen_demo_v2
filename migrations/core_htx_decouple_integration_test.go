package migrations_test

import (
	"context"
	"os"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"go.yaml.in/yaml/v3"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/modreg"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/pgtest"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/migrations"
)

// NDC-CORE-DECOUPLE (#322; ADR-0061 bổ sung 30/11/2026, báo cáo #324 D-12): ở DB, lõi không phụ thuộc bảng của hệ HTX.
// Module lõi = hệ core của tools/sysboundary/boundary.yaml. Sau migrate tới head:
//  1. không view nào trong schema của module lõi phụ thuộc (pg_depend qua pg_rewrite) quan hệ của schema pf_coop —
//     W3.3 (pf 000132) đã để view pf_geo_pub.v1_plot_* bám OID bảng pf_coop;
//  2. không vai nhóm r_<module> hay r_<module>_pub của module lõi có quyền trên bảng, view, chuỗi số pf_coop: dữ liệu
//     HTX chỉ đến lõi qua view hệ HTX công bố (pf_cooperative_pub) hoặc cổng do hệ HTX cài.
func TestCoreHasNoHTXTableDependency_NDC322(t *testing.T) {
	ctx := context.Background()
	raw, err := os.ReadFile("../tools/sysboundary/boundary.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Systems map[string][]string `yaml:"systems"`
	}
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	reg, err := modreg.Load("..")
	if err != nil {
		t.Fatal(err)
	}
	var schemas, roles []string
	for _, m := range reg.Modules() {
		if !slices.Contains(cfg.Systems["core"], m.Dir()) || len(m.OwnsSchema) == 0 {
			continue
		}
		schemas = append(schemas, m.OwnsSchema...)
		roles = append(roles, modreg.DBRole(m.Name), modreg.PubRole(m.Name))
	}
	if !slices.Contains(schemas, "pf_geo_pub") || !slices.Contains(roles, "r_metrics") {
		t.Fatalf("danh sách lõi thiếu pf/geo hoặc pf/metrics: %v %v", schemas, roles)
	}

	admin := pgtest.Get(t).AdminPool(t, migrations.PF)
	rows, err := admin.Query(ctx, `
	  SELECT DISTINCT v.oid::regclass::text || ' ← ' || b.oid::regclass::text
	    FROM pg_class v JOIN pg_namespace n ON n.oid = v.relnamespace
	    JOIN pg_rewrite rw ON rw.ev_class = v.oid
	    JOIN pg_depend d ON d.objid = rw.oid AND d.classid = 'pg_rewrite'::regclass AND d.refclassid = 'pg_class'::regclass
	    JOIN pg_class b ON b.oid = d.refobjid AND b.oid <> v.oid
	   WHERE n.nspname = ANY($1) AND b.relnamespace = 'pf_coop'::regnamespace
	   ORDER BY 1`, schemas)
	if err != nil {
		t.Fatal(err)
	}
	deps, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(deps) > 0 {
		t.Errorf("view lõi phụ thuộc bảng hệ HTX: %v %v", deps, err)
	}

	rows, err = admin.Query(ctx, `
	  SELECT r.rolname || ' → ' || c.oid::regclass::text
	    FROM pg_class c CROSS JOIN pg_roles r
	   WHERE c.relnamespace = 'pf_coop'::regnamespace AND c.relkind IN ('r', 'p', 'v', 'm', 'f', 'S') AND r.rolname = ANY($1)
	     AND ((c.relkind <> 'S' AND has_table_privilege(r.oid, c.oid, 'SELECT, INSERT, UPDATE, DELETE, TRUNCATE, REFERENCES, TRIGGER'))
	       OR (c.relkind = 'S' AND has_sequence_privilege(r.oid, c.oid, 'USAGE, SELECT, UPDATE')))
	   ORDER BY 1 LIMIT 20`, roles)
	if err != nil {
		t.Fatal(err)
	}
	grants, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(grants) > 0 {
		t.Errorf("vai lõi có quyền trên pf_coop: %v %v", grants, err)
	}
}
