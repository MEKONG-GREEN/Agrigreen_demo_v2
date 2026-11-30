package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fixture dựng một repo nhỏ đủ mọi quy tắc: mỗi tệp gây đúng các cạnh liệt kê ở wantFixture.
var fixture = map[string]string{
	"go.mod": "module example.com/ag\n\ngo 1.26\n",
	"tools/sysboundary/boundary.yaml": `systems:
  htx: [internal/platform/cooperative]
  mkg: [internal/mkg, internal/platform/cropcycle]
  cgh: [internal/platform/mechanization]
  core: [internal/platform/geo, internal/platform/notify, internal/platform/party]
out_of_scope: [internal/kn]
composition_roots: [cmd]
foreign_names: {mkg_sync: mkg, ValveGrants: mkg}
migrations_root: migrations
`,
	"internal/platform/cooperative/module.yaml":   "name: pf/cooperative\nowns_schema: [pf_coop, pf_cooperative_pub]\n",
	"internal/platform/cropcycle/module.yaml":     "name: pf/cropcycle\nowns_schema: [pf_cropcycle, pf_cropcycle_pub]\n",
	"internal/platform/geo/module.yaml":           "name: pf/geo\nowns_schema: [pf_geo, pf_geo_pub]\n",
	"internal/platform/mechanization/module.yaml": "name: pf/mechanization\nowns_schema: [pf_mechanization, pf_mechanization_pub]\n",
	"internal/platform/party/module.yaml":         "name: pf/party\nowns_schema: [pf_party]\n",
	"internal/kn/price/module.yaml":               "name: kn/price\nowns_schema: [pf_price]\n",
	// View lõi tạo trên bảng lõi, rồi bảng bị chuyển sang schema HTX (W3.3) → view lõi đọc dữ liệu HTX.
	"migrations/pf/000001_pf_geo_x.up.sql": "CREATE VIEW pf_geo_pub.v1_plot AS SELECT * FROM pf_geo.plot;\n" +
		"CREATE OR REPLACE VIEW pf_geo_pub.v1_road AS SELECT * FROM pf_geo.road;\n" +
		"CREATE VIEW pf_geo_pub.v1_moved AS SELECT * FROM pf_geo.plot;\n",
	// #322: view lõi đang đọc bảng HTX chuyển nguyên sang schema HTX (ALTER TABLE áp cho view) → hệ HTX công bố, hết cạnh.
	"migrations/pf/000004_pf_cooperative_pub_y.up.sql": "ALTER TABLE pf_geo_pub.v1_moved SET SCHEMA pf_cooperative_pub;\n",
	// View MKG trên bảng MKG (sau bị chuyển); view tạm rồi xóa không tính; chú thích không tính.
	"migrations/pf/000002_pf_cropcycle_x.up.sql": "-- SELECT * FROM pf_coop.plot\n" +
		"CREATE VIEW pf_cropcycle_pub.v1_event AS\n  SELECT * FROM pf_cropcycle.event;\n" +
		"CREATE VIEW pf_cropcycle_pub.v1_tmp AS SELECT * FROM pf_coop.plot;\nDROP VIEW IF EXISTS pf_cropcycle_pub.v1_tmp;\n",
	"migrations/pf/000003_pf_cooperative_move.up.sql": "ALTER TABLE pf_geo.plot SET SCHEMA pf_coop;\n" +
		"ALTER TABLE IF EXISTS pf_cropcycle.event SET SCHEMA pf_coop;\n" +
		// HTX công bố view trên bảng của mình và bảng lõi (hệ → lõi được).
		"CREATE VIEW pf_cooperative_pub.v1_plot AS SELECT * FROM pf_coop.plot JOIN pf_party.org USING (id);\n" +
		// View của KN (ngoài phạm vi) không tính.
		"CREATE VIEW pf_price.v AS SELECT * FROM pf_coop.plot;\n",
	// MKG: import port HTX (cấm), port lõi (được); SQL lõi được, _pub HTX cấm; tên của chính MKG không tính.
	"internal/platform/cropcycle/app/app.go": `package app

import (
	_ "example.com/ag/internal/platform/cooperative/port"
	_ "example.com/ag/internal/platform/cropcycle/port"
	_ "example.com/ag/internal/platform/party/port"
)

const q = "SELECT 1 FROM pf_party.org JOIN pf_cooperative_pub.v1_plot USING (id)"
const RoleMKGSync = "mkg_sync"
`,
	// Kiểm thử không tính.
	"internal/platform/cropcycle/app/app_test.go": "package app\n\nimport _ \"example.com/ag/internal/platform/mechanization/port\"\n",
	// Lõi: import port MKG (cấm), port lõi (được); đọc view lõi đang chứa dữ liệu HTX (cấm), view lõi thuần (được), _pub
	// CGH (cấm); tên khái niệm MKG (cấm); chú thích không tính.
	"internal/platform/notify/notify.go": `package notify

import (
	_ "example.com/ag/internal/platform/cropcycle/port"
	_ "example.com/ag/internal/platform/geo/port"
)

// SELECT * FROM pf_coop.plot — chú thích.
const q = "SELECT 1 FROM pf_geo_pub.v1_plot UNION SELECT 1 FROM pf_geo_pub.v1_road"
const m = "SELECT 1 FROM pf_mechanization_pub.v1_run"
const RolePartnerSync = "mkg_sync"
const src = "pf_coop.bm-04"
`,
	"internal/platform/party/port/sharing.go": "package port\n\ntype ValveGrants interface{}\n",
	// HTX: port lõi được, port CGH cấm.
	"internal/platform/cooperative/app/app.go": `package app

import (
	_ "example.com/ag/internal/platform/geo/port"
	_ "example.com/ag/internal/platform/mechanization/port"
	_ "example.com/ag/internal/platform/party/port"
)
`,
	// Cùng hệ MKG được; MKG → HTX cấm.
	"internal/mkg/hub/hub.go": "package hub\n\nimport (\n\t_ \"example.com/ag/internal/mkg/fieldops/port\"\n\t_ \"example.com/ag/internal/platform/cooperative/port\"\n)\n",
	// Ngoài phạm vi (KN) và không phải module (internal/shared) không tính.
	"internal/kn/price/price.go":  "package price\n\nimport _ \"example.com/ag/internal/platform/cooperative/port\"\n",
	"internal/shared/x/x.go":      "package x\n\nimport _ \"example.com/ag/internal/platform/cooperative/port\"\n\nconst r = \"mkg_sync\"\n",
	"cmd/worker/main.go":          "package main\n\nimport (\n\t_ \"example.com/ag/internal/platform/cooperative\"\n\t_ \"example.com/ag/internal/platform/geo\"\n)\n",
	"cmd/api-platform/wiring.go":  "package main\n\nimport (\n\t_ \"example.com/ag/internal/platform/cooperative/port\"\n\t_ \"example.com/ag/internal/platform/cropcycle/port\"\n\t_ \"example.com/ag/internal/platform/geo/port\"\n)\n",
	"cmd/api-platform/wiring2.go": "package main\n\nimport _ \"example.com/ag/internal/mkg/hub\"\n",
}

var wantFixture = []Coupling{
	{Rule: RuleImport, From: "internal/mkg/hub/hub.go", To: "internal/platform/cooperative/port"},
	{Rule: RuleImport, From: "internal/platform/cooperative/app/app.go", To: "internal/platform/mechanization/port"},
	{Rule: RuleImport, From: "internal/platform/cropcycle/app/app.go", To: "internal/platform/cooperative/port"},
	{Rule: RuleImport, From: "internal/platform/notify/notify.go", To: "internal/platform/cropcycle/port"},
	{Rule: RuleName, From: "internal/platform/notify/notify.go", To: "mkg_sync"},
	{Rule: RuleName, From: "internal/platform/party/port/sharing.go", To: "ValveGrants"},
	{Rule: RuleSQL, From: "internal/platform/cropcycle/app/app.go", To: "pf_cooperative_pub.v1_plot"},
	{Rule: RuleSQL, From: "internal/platform/notify/notify.go", To: "pf_geo_pub.v1_plot"},
	{Rule: RuleSQL, From: "internal/platform/notify/notify.go", To: "pf_mechanization_pub.v1_run"},
	{Rule: RuleView, From: "pf_cropcycle_pub.v1_event", To: "pf_coop.event"},
	{Rule: RuleView, From: "pf_geo_pub.v1_plot", To: "pf_coop.plot"},
	{Rule: RuleWire, From: "cmd/api-platform/wiring.go", To: "htx+mkg"},
}

func writeFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range fixture {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func scanFixture(t *testing.T, root string) []Coupling {
	t.Helper()
	cfg, err := LoadConfig(filepath.Join(root, "tools/sysboundary/boundary.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := Scan(root, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// withRef gắn mã D-xx giả cho mọi mục (baseline bắt buộc có ref).
func withRef(cs []Coupling) []Coupling {
	out := slices.Clone(cs)
	for i := range out {
		out[i].Ref = "D-01"
	}
	return out
}

// Mỗi quy tắc bắt đúng cạnh cấm; hướng hệ → lõi, cùng hệ, kiểm thử, chú thích, view đã xóa, KN và internal/shared
// không tính.
func TestScanFixture(t *testing.T) {
	got := scanFixture(t, writeFixture(t))
	want := slices.Clone(wantFixture)
	sortCouplings(want)
	if !slices.Equal(got, want) {
		var b strings.Builder
		for _, c := range got {
			b.WriteString("\n  got  " + c.String())
		}
		for _, c := range want {
			b.WriteString("\n  want " + c.String())
		}
		t.Fatalf("cạnh lệch:%s", b.String())
	}
}

// Module chưa xếp hệ làm công cụ báo lỗi (module mới phải chọn hệ).
func TestUnclassifiedModule(t *testing.T) {
	root := writeFixture(t)
	if err := os.MkdirAll(filepath.Join(root, "internal/platform/newmod"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "internal/platform/newmod/x.go"), []byte("package newmod\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(filepath.Join(root, "tools/sysboundary/boundary.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Scan(root, cfg); err == nil || !strings.Contains(err.Error(), "internal/platform/newmod chưa xếp hệ") {
		t.Fatalf("module chưa xếp hệ phải lỗi: %v", err)
	}
}

// Cổng: baseline đúng → 0; cạnh mới → hỏng "MỚI"; mục lỗi thời → hỏng "LỖI THỜI"; -prune chỉ bỏ mục lỗi thời.
func TestRunGate(t *testing.T) {
	root := writeFixture(t)
	cfg, bl := "tools/sysboundary/boundary.yaml", "tools/sysboundary/baseline.yaml"
	if err := os.WriteFile(filepath.Join(root, bl), FormatBaseline(withRef(wantFixture)), 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if rc := run(&out, root, cfg, bl, "", false, false); rc != 0 {
		t.Fatalf("baseline đúng: rc=%d\n%s", rc, out.String())
	}

	// Cạnh mới: lõi pf/notify import port HTX ở tệp khác.
	newFile := filepath.Join(root, "internal/platform/notify/app/new.go")
	if err := os.MkdirAll(filepath.Dir(newFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newFile, []byte("package app\n\nimport coopport \"example.com/ag/internal/platform/cooperative/port\"\n\nvar _ coopport.X\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if rc := run(&out, root, cfg, bl, "", false, false); rc != 1 || !strings.Contains(out.String(), "MỚI    import: internal/platform/notify/app/new.go -> internal/platform/cooperative/port") {
		t.Fatalf("cạnh mới phải hỏng: rc=%d\n%s", rc, out.String())
	}
	out.Reset()
	if rc := run(&out, root, cfg, bl, "", false, true); rc != 1 {
		t.Fatalf("-prune không được nuốt cạnh mới: rc=%d\n%s", rc, out.String())
	}
	if err := os.Remove(newFile); err != nil {
		t.Fatal(err)
	}

	// Gỡ một cạnh → mục lỗi thời → hỏng; -prune bỏ mục, giữ ref các mục còn lại, cổng xanh lại.
	if err := os.Remove(filepath.Join(root, "internal/mkg/hub/hub.go")); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if rc := run(&out, root, cfg, bl, "", false, false); rc != 1 || !strings.Contains(out.String(), "LỖI THỜI import: internal/mkg/hub/hub.go") {
		t.Fatalf("mục lỗi thời phải hỏng: rc=%d\n%s", rc, out.String())
	}
	out.Reset()
	if rc := run(&out, root, cfg, bl, "", false, true); rc != 0 {
		t.Fatalf("-prune: rc=%d\n%s", rc, out.String())
	}
	got, err := LoadBaseline(filepath.Join(root, bl))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(wantFixture)-1 {
		t.Fatalf("-prune: baseline %d mục, muốn %d", len(got), len(wantFixture)-1)
	}
}

// Baseline đọc lại đúng như ghi; mục trùng, thiếu trường hoặc thiếu ref D-xx bị từ chối.
func TestBaselineFormat(t *testing.T) {
	cs := withRef(wantFixture)
	cs[0].Ref = "D-09 D-21 D-24"
	got, err := parseBaseline(FormatBaseline(cs), "x")
	if err != nil {
		t.Fatal(err)
	}
	sortCouplings(cs)
	if !slices.Equal(got, cs) {
		t.Fatalf("vòng ghi/đọc lệch:\n%v\n%v", got, cs)
	}
	for _, bad := range []string{
		"couplings:\n  - {rule: a, from: b, to: c, ref: D-01}\n  - {rule: a, from: b, to: c, ref: D-02}\n",
		"couplings:\n  - {rule: a, from: b, ref: D-01}\n",
		"couplings:\n  - {rule: a, from: b, to: c}\n",
		"couplings:\n  - {rule: a, from: b, to: c, ref: D-1}\n",
	} {
		if _, err := parseBaseline([]byte(bad), "x"); err == nil {
			t.Fatalf("phải bị từ chối:\n%s", bad)
		}
	}
}

// -base: baseline không được có mục vắng ở baseline của nhánh đích; ref sai không được thành lần khởi tạo.
func TestBaseOnlyShrinks(t *testing.T) {
	root := writeFixture(t)
	cfg, bl := "tools/sysboundary/boundary.yaml", "tools/sysboundary/baseline.yaml"
	if err := os.WriteFile(filepath.Join(root, bl), FormatBaseline(withRef(wantFixture[1:])), 0o644); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) {
		t.Helper()
		c := exec.Command("git", args...)
		c.Dir = root
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git("init", "-q")
	git("add", ".")
	git("-c", "user.name=Boundary test", "-c", "user.email=test@example.invalid", "commit", "-qm", "baseline")

	var out bytes.Buffer
	if rc := run(&out, root, cfg, bl, "missing-branch-reference", false, false); rc != 2 || !strings.Contains(out.String(), "không đọc được nhánh đích") {
		t.Fatalf("ref sai đã bỏ cổng: rc=%d %s", rc, out.String())
	}
	// Ghi nhận cạnh mới vào baseline thay vì gỡ → hỏng dù khớp mã.
	if err := os.WriteFile(filepath.Join(root, bl), FormatBaseline(withRef(wantFixture)), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if rc := run(&out, root, cfg, bl, "HEAD", false, false); rc != 1 || !strings.Contains(out.String(), "THÊM VÀO BASELINE import: internal/mkg/hub/hub.go") {
		t.Fatalf("baseline tăng phải hỏng: rc=%d %s", rc, out.String())
	}
}

// Cổng trên repo thật: cạnh hiện có đúng baseline đã commit (giống `go run ./tools/sysboundary`).
func TestRepoMatchesBaseline(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if rc := run(&out, root, "tools/sysboundary/boundary.yaml", "tools/sysboundary/baseline.yaml", "", false, false); rc != 0 {
		t.Fatalf("rc=%d\n%s", rc, out.String())
	}
}

// NDC-CORE-DECOUPLE (#322): mã lõi (hệ core của boundary.yaml và internal/shared), không phải kiểm thử, không nhắc
// bảng của hệ HTX "pf_coop." — kể cả chú thích (quy tắc sql chỉ xét chuỗi). Lõi đọc dữ liệu HTX qua cổng do hệ HTX
// cài hoặc hợp đồng _pub hệ HTX công bố.
func TestCoreCodeNoHTXTables(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(filepath.Join(root, "tools/sysboundary/boundary.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var bad []string
	for _, dir := range append(slices.Clone(cfg.Systems[Core]), "internal/shared") {
		err := filepath.WalkDir(filepath.Join(root, filepath.FromSlash(dir)), func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return err
			}
			src, err := os.ReadFile(p) //nolint:gosec // tệp trong repo
			if err != nil {
				return err
			}
			for i, line := range strings.Split(string(src), "\n") {
				if strings.Contains(line, "pf_coop.") {
					bad = append(bad, fmt.Sprintf("%s:%d", rel(root, p), i+1))
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(bad) > 0 {
		t.Fatalf("mã lõi nhắc bảng hệ HTX pf_coop.: %v", bad)
	}
}
