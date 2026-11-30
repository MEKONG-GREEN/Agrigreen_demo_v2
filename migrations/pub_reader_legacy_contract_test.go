package migrations_test

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/dbadmin"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/modreg"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/pgtest"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/migrations"
)

func TestLegacyPublishedReaderAccessContract(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.Get(t).AdminPool(t, migrations.PF)
	groups := dbadmin.ModuleGroups()
	readers := []string{dbadmin.AggRole}
	schemas := []string{}
	for _, g := range groups {
		if !slices.Contains(g.Clusters, migrations.PF) {
			continue
		}
		readers = append(readers, g.Role)

	}
	for _, entry := range modreg.Catalog() {
		if !slices.Contains(entry.Zones, "pf") {
			continue
		}
		for _, schema := range entry.OwnsSchema {
			if strings.HasSuffix(schema, "_pub") {
				schemas = append(schemas, schema)
			}
		}
	}
	slices.Sort(readers)
	readers = slices.Compact(readers)
	slices.Sort(schemas)
	schemas = slices.Compact(schemas)
	if len(readers) < 20 || len(schemas) < 5 {
		t.Fatal("incomplete legacy role/schema inventory")
	}
	type roleFlags struct {
		Role                      string
		Inherit, BypassRLS, Login bool
	}
	type access struct{ Reader, View string }
	type membership struct{ Reader, Granted string }
	flags := []roleFlags{}
	rows, err := pool.Query(ctx, "SELECT rolname,rolinherit,rolbypassrls,rolcanlogin FROM pg_roles WHERE rolname=ANY($1) ORDER BY rolname", readers)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var f roleFlags
		if err := rows.Scan(&f.Role, &f.Inherit, &f.BypassRLS, &f.Login); err != nil {
			t.Fatal(err)
		}
		flags = append(flags, f)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	allowed := []access{}
	rows, err = pool.Query(ctx, `SELECT r.rolname,n.nspname||'.'||c.relname
      FROM pg_roles r CROSS JOIN pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
      WHERE r.rolname=ANY($1) AND n.nspname=ANY($2) AND c.relkind='v'
        AND has_schema_privilege(r.rolname,n.oid,'USAGE') AND has_table_privilege(r.rolname,c.oid,'SELECT')
      ORDER BY r.rolname,n.nspname,c.relname`, readers, schemas)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var a access
		if err := rows.Scan(&a.Reader, &a.View); err != nil {
			t.Fatal(err)
		}
		allowed = append(allowed, a)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	members := []membership{}
	rows, err = pool.Query(ctx, `SELECT r.rolname,g.rolname FROM pg_auth_members m
      JOIN pg_roles r ON r.oid=m.member JOIN pg_roles g ON g.oid=m.roleid
      WHERE r.rolname=ANY($1) AND right(g.rolname,4)='_pub'
      ORDER BY r.rolname,g.rolname`, readers)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var m membership
		if err := rows.Scan(&m.Reader, &m.Granted); err != nil {
			t.Fatal(err)
		}
		members = append(members, m)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	if len(flags) != len(readers) || len(allowed) == 0 || len(members) == 0 {
		t.Fatal("missing actual ACL snapshot")
	}
	// The new dormant guest role has no owner-data published-view capability,
	// including transitive membership that would permit a later SET ROLE.
	for _, a := range allowed {
		if a.Reader == "r_guestlink" {
			t.Fatalf("guestlink must not read published view %s", a.View)
		}
	}
	var guestPublishedRoles []string
	if err := pool.QueryRow(ctx, `SELECT coalesce(array_agg(rolname::text ORDER BY rolname), ARRAY[]::text[])
		FROM pg_roles WHERE right(rolname,4)='_pub'
		AND pg_has_role('r_guestlink'::regrole, oid, 'MEMBER')`).Scan(&guestPublishedRoles); err != nil {
		t.Fatal(err)
	}
	if len(guestPublishedRoles) != 0 {
		t.Fatalf("guestlink must not inherit or assume published-reader roles: %v", guestPublishedRoles)
	}
	type snapshot struct {
		Roles       []roleFlags
		Access      []access
		Memberships []membership
	}
	wantRaw, err := os.ReadFile("../tests/golden/pub-reader-access.json")
	if err != nil {
		t.Fatal(err)
	}
	var want, additions snapshot
	if err := json.Unmarshal(wantRaw, &want); err != nil {
		t.Fatal(err)
	}
	// Keep all frozen OLD flags/access/memberships and permit only separately reviewed additions.
	addRaw, err := os.ReadFile("../tests/golden/htx-published-access-additions.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(addRaw, &additions); err != nil {
		t.Fatal(err)
	}
	if len(additions.Roles) != 0 {
		t.Fatal("role flag changes are not approved additions")
	}
	platformRaw, err := os.ReadFile("../tests/golden/platform-published-access-additions.json")
	if err != nil {
		t.Fatal(err)
	}
	var platform snapshot
	if err := json.Unmarshal(platformRaw, &platform); err != nil {
		t.Fatal(err)
	}
	if len(platform.Roles) != 0 {
		t.Fatal("platform role flag changes are not approved")
	}
	additions.Access = append(additions.Access, platform.Access...)
	additions.Memberships = append(additions.Memberships, platform.Memberships...)
	knRaw, err := os.ReadFile("../tests/golden/kn-htx-reader-access-additions.json")
	if err != nil {
		t.Fatal(err)
	}
	var kn snapshot
	if err := json.Unmarshal(knRaw, &kn); err != nil {
		t.Fatal(err)
	}
	if len(kn.Roles) != 0 {
		t.Fatal("KN role flag changes are not approved")
	}
	additions.Access = append(additions.Access, kn.Access...)
	additions.Memberships = append(additions.Memberships, kn.Memberships...)
	platformKNRaw, err := os.ReadFile("../tests/golden/kn-platform-reader-access-additions.json")
	if err != nil {
		t.Fatal(err)
	}
	var platformKN snapshot
	if err := json.Unmarshal(platformKNRaw, &platformKN); err != nil {
		t.Fatal(err)
	}
	if len(platformKN.Roles) != 0 {
		t.Fatal("KN platform reader role flag changes are not approved")
	}
	additions.Access = append(additions.Access, platformKN.Access...)
	additions.Memberships = append(additions.Memberships, platformKN.Memberships...)
	// PA1-HTX-SUPPORT-GPSLOG (#313): view chỉ-để-chép pf_extension_pub.v1_support_request_export — đọc qua membership
	// r_extension_pub sẵn có (không thêm membership, không mã ứng dụng nào đọc).
	supportRaw, err := os.ReadFile("../tests/golden/pa1-support-export-access-additions.json")
	if err != nil {
		t.Fatal(err)
	}
	var support snapshot
	if err := json.Unmarshal(supportRaw, &support); err != nil {
		t.Fatal(err)
	}
	if len(support.Roles) != 0 || len(support.Memberships) != 0 {
		t.Fatal("#313 support export adds view access only")
	}
	additions.Access = append(additions.Access, support.Access...)
	// NDC-ANCHOR-SERVICE (#316): sổ neo HTX ở lõi công bố pf_party_pub.v1_htx_anchor_aliases (đọc qua r_party_pub sẵn có);
	// hệ HTX (r_cooperative) thành viên r_party_pub để đọc trạng thái xác nhận/bí danh thay bảng pf_coop.htx_anchor* cũ.
	anchorRaw, err := os.ReadFile("../tests/golden/ndc316-anchor-aliases-access-additions.json")
	if err != nil {
		t.Fatal(err)
	}
	var anchorAccess snapshot
	if err := json.Unmarshal(anchorRaw, &anchorAccess); err != nil {
		t.Fatal(err)
	}
	if len(anchorAccess.Roles) != 0 || len(anchorAccess.Memberships) != 1 {
		t.Fatal("#316 adds view access and one r_cooperative → r_party_pub membership only")
	}
	additions.Access = append(additions.Access, anchorAccess.Access...)
	additions.Memberships = append(additions.Memberships, anchorAccess.Memberships...)
	// NDC-SHARE-FIELD-SCOPE (#317): hệ HTX công bố 3 view hồ sơ dùng chung (phụ lục A ADR-0061) — các vai đã là thành viên
	// r_cooperative_pub đọc được; hệ HTX tự đọc cho cổng partyport.SharedHTXData (pf/cooperative khai consumes.publications)
	// nên r_cooperative thêm membership r_cooperative_pub (đọc mọi view của schema, mã chỉ truy vấn confirmations, plots và
	// 3 view shared_*). Lõi r_party không có quyền nào trên pf_cooperative_pub.
	ndcRaw, err := os.ReadFile("../tests/golden/ndc317-shared-htx-access-additions.json")
	if err != nil {
		t.Fatal(err)
	}
	var ndc snapshot
	if err := json.Unmarshal(ndcRaw, &ndc); err != nil {
		t.Fatal(err)
	}
	if len(ndc.Roles) != 0 {
		t.Fatal("#317 adds no role flag changes")
	}
	additions.Access = append(additions.Access, ndc.Access...)
	additions.Memberships = append(additions.Memberships, ndc.Memberships...)
	// NDC-CORE-DECOUPLE (#322): view lõi pf_geo_pub.v1_plot_event, v1_plot_boundary (bám OID bảng pf_coop từ W3.3) chuyển
	// nguyên sang pf_cooperative_pub, thêm pf_cooperative_pub.v1_boundary_geometry — vai đã là thành viên r_cooperative_pub
	// đọc được; r_agg, r_metrics thôi đọc hai view cũ dưới tên pf_geo_pub. Không đổi vai hay membership.
	moveRaw, err := os.ReadFile("../tests/golden/ndc322-plot-ledger-access-moves.json")
	if err != nil {
		t.Fatal(err)
	}
	var move struct {
		snapshot
		Removed []access
	}
	if err := json.Unmarshal(moveRaw, &move); err != nil {
		t.Fatal(err)
	}
	if len(move.Roles) != 0 || len(move.Memberships) != 0 || len(move.Removed) != 4 {
		t.Fatal("#322 moves view access only")
	}
	additions.Access = append(additions.Access, move.Access...)
	want.Access = slices.DeleteFunc(want.Access, func(a access) bool { return slices.Contains(move.Removed, a) })
	// NDC-MKG-CROPCYCLE-PUB (#328): view pf_cropcycle_pub.v1_season_event, v1_harvest_declaration (bám OID bảng pf_coop từ
	// W3.3) chuyển nguyên sang pf_cooperative_pub — vai đã là thành viên r_cooperative_pub đọc được; r_agg, r_metrics thôi
	// đọc hai view dưới tên pf_cropcycle_pub. Không đổi vai hay membership.
	ccRaw, err := os.ReadFile("../tests/golden/ndc328-season-harvest-access-moves.json")
	if err != nil {
		t.Fatal(err)
	}
	var ccMove struct {
		snapshot
		Removed []access
	}
	if err := json.Unmarshal(ccRaw, &ccMove); err != nil {
		t.Fatal(err)
	}
	if len(ccMove.Roles) != 0 || len(ccMove.Memberships) != 0 || len(ccMove.Removed) != 4 {
		t.Fatal("#328 moves view access only")
	}
	additions.Access = append(additions.Access, ccMove.Access...)
	want.Access = slices.DeleteFunc(want.Access, func(a access) bool { return slices.Contains(ccMove.Removed, a) })
	// #184 adds a new dormant capability role, not a change to any frozen OLD role.
	// Keep its flags exact and leave Access/Memberships empty: any inherited or
	// direct published-view grant to r_guestlink must still fail this snapshot.
	if slices.ContainsFunc(want.Roles, func(r roleFlags) bool { return r.Role == "r_guestlink" }) {
		t.Fatal("new guestlink role must not be added to the frozen OLD snapshot")
	}
	want.Roles = append(want.Roles, roleFlags{Role: "r_guestlink", Inherit: true, BypassRLS: false, Login: false})
	slices.SortFunc(want.Roles, func(a, b roleFlags) int { return strings.Compare(a.Role, b.Role) })
	want.Access = append(want.Access, additions.Access...)
	want.Memberships = append(want.Memberships, additions.Memberships...)
	slices.SortFunc(want.Access, func(a, b access) int {
		if d := strings.Compare(a.Reader, b.Reader); d != 0 {
			return d
		}
		return strings.Compare(a.View, b.View)
	})
	slices.SortFunc(want.Memberships, func(a, b membership) int {
		if d := strings.Compare(a.Reader, b.Reader); d != 0 {
			return d
		}
		return strings.Compare(a.Granted, b.Granted)
	})
	got := snapshot{flags, allowed, members}
	if !reflect.DeepEqual(want, got) {
		raw, _ := json.Marshal(got)
		t.Fatalf("publication access differs from frozen OLD plus reviewed additions: %s", raw)
	}
}
