package migrations_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/pgtest"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/migrations"
)

// Cổng W5.6 (ADR-0034 §1, §3, §5 — "không bao giờ tổng hợp"), cụm pf sau khi migrate tới head, với hai sổ song phương ở
// lõi pf_apiclient.bilateral_pair_event, pf_apiclient.bilateral_record (NDC-MKG-VALVE-BILATERAL #330) và hai sổ cũ của hệ
// HTX pf_coop.bilateral_* (chỉ đọc từ #330):
//
//  1. chỉ vai nhóm của module chủ có quyền — sổ lõi: r_apiclient SELECT + INSERT; sổ cũ: r_cooperative chỉ SELECT — không
//     r_agg, không vai module khác, không vai đăng nhập trực tiếp (quyền hiệu lực qua membership được phép);
//  2. không view / view vật chất hóa nào (kể cả *_pub) đọc các bảng;
//  3. đúng một chính sách, PERMISSIVE, mang biểu thức hai bên (counterparty_tenant_id + app.node_id), WITH CHECK ràng
//     phía tác giả; FORCE RLS. Bảng bản ghi ở lõi có thêm đúng một nhánh đọc tổng hợp, chỉ roll_count_statement, chỉ khi
//     app.bilateral_read = 'aggregate' (D-01, ADR-0034 §5 bổ sung), không có ở WITH CHECK.
func TestBilateralLedgersIsolated_W56(t *testing.T) {
	ctx := context.Background()
	env := pgtest.Get(t)
	admin := env.AdminPool(t, migrations.PF)
	owners := map[string]struct {
		role  string
		privs []string
	}{
		"pf_apiclient.bilateral_pair_event": {"r_apiclient", []string{"SELECT", "INSERT"}},
		"pf_apiclient.bilateral_record":     {"r_apiclient", []string{"SELECT", "INSERT"}},
		"pf_coop.bilateral_pair_event":      {"r_cooperative", []string{"SELECT"}},
		"pf_coop.bilateral_record":          {"r_cooperative", []string{"SELECT"}},
	}
	for _, tbl := range []string{"pf_apiclient.bilateral_pair_event", "pf_apiclient.bilateral_record", "pf_coop.bilateral_pair_event",
		"pf_coop.bilateral_record"} {
		own := owners[tbl]
		rows, err := admin.Query(ctx, `SELECT grantee, privilege_type FROM information_schema.role_table_grants
		  WHERE table_schema || '.' || table_name = $1 AND grantee <> (SELECT pg_get_userbyid(relowner) FROM pg_class WHERE oid = $1::regclass)`, tbl)
		if err != nil {
			t.Fatal(err)
		}
		var bad []string
		for rows.Next() {
			var g, p string
			if err := rows.Scan(&g, &p); err != nil {
				t.Fatal(err)
			}
			if g != own.role || !slices.Contains(own.privs, p) {
				bad = append(bad, g+" "+p)
			}
		}
		rows.Close()
		if len(bad) > 0 {
			t.Errorf("%s: quyền ngoài %s %v: %v", tbl, own.role, own.privs, bad)
		}
		var aggSel bool
		if err := admin.QueryRow(ctx, `SELECT has_table_privilege('r_agg', $1::regclass, 'SELECT')`, tbl).Scan(&aggSel); err != nil {
			t.Fatal(err)
		}
		if aggSel {
			t.Errorf("%s: r_agg không được đọc (ADR-0034 §5)", tbl)
		}
		var views []string
		vr, err := admin.Query(ctx, `SELECT DISTINCT v.oid::regclass::text FROM pg_depend d JOIN pg_rewrite rw ON rw.oid = d.objid
		  JOIN pg_class v ON v.oid = rw.ev_class WHERE d.refobjid = $1::regclass AND v.oid <> $1::regclass`, tbl)
		if err != nil {
			t.Fatal(err)
		}
		for vr.Next() {
			var v string
			if err := vr.Scan(&v); err != nil {
				t.Fatal(err)
			}
			views = append(views, v)
		}
		vr.Close()
		if len(views) > 0 {
			t.Errorf("%s: không view nào được đọc sổ song phương: %v", tbl, views)
		}
		var n int
		var permissive, force bool
		var qual, check string
		if err := admin.QueryRow(ctx, `SELECT count(*) OVER (), p.polpermissive, c.relforcerowsecurity,
		    pg_get_expr(p.polqual, p.polrelid), pg_get_expr(p.polwithcheck, p.polrelid)
		  FROM pg_policy p JOIN pg_class c ON c.oid = p.polrelid WHERE p.polrelid = $1::regclass AND p.polname = 'p_tenant'`, tbl).
			Scan(&n, &permissive, &force, &qual, &check); err != nil {
			t.Fatalf("%s: chính sách p_tenant: %v", tbl, err)
		}
		var total int
		if err := admin.QueryRow(ctx, `SELECT count(*) FROM pg_policy WHERE polrelid = $1::regclass AND polpermissive`, tbl).Scan(&total); err != nil {
			t.Fatal(err)
		}
		if total != 1 || !permissive || !force || !strings.Contains(qual, "counterparty_tenant_id") || !strings.Contains(qual, "app.node_id") ||
			!strings.Contains(check, "author_side") {
			t.Errorf("%s: một chính sách hai bên (permissive=%v, force=%v, tổng permissive=%d): USING %s WITH CHECK %s", tbl, permissive, force, total, qual, check)
		}
		aggregate := strings.Contains(qual, "app.bilateral_read")
		if want := tbl == "pf_apiclient.bilateral_record"; aggregate != want || strings.Contains(check, "app.bilateral_read") ||
			(want && !strings.Contains(qual, "roll_count_statement")) {
			t.Errorf("%s: nhánh đọc tổng hợp (chỉ roll_count_statement ở bảng bản ghi lõi, không ở WITH CHECK): USING %s WITH CHECK %s", tbl, qual, check)
		}
	}
}
