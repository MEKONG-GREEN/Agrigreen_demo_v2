// Lệnh sysboundary là cổng ranh giới giữa các hệ dùng chung nền tảng — MKG, HTX, CGH và lõi (gói
// NDC-MKG-BOUNDARY-GATE #325, báo cáo rà soát #324 docs/kn/tach-he-thong/mkg-ranh-gioi-2026-11.md, ADR-0061 bổ sung
// 30/11/2026). Khung chép từ tools/knboundary: quét mã Go và migration, liệt kê mọi cạnh chéo hệ theo quy tắc ở
// tools/sysboundary/boundary.yaml, rồi so với danh sách nền tools/sysboundary/baseline.yaml.
//
//   - Cạnh MỚI (không có trong baseline) → hỏng.
//   - Mục baseline LỖI THỜI (cạnh đã gỡ) → hỏng: xóa mục trong cùng PR (chạy -prune).
//   - -base <ref>: baseline không được có mục nào vắng ở baseline của <ref> (CI so với nhánh đích) — danh sách chỉ co lại.
//
// Chạy:
//
//	go run ./tools/sysboundary                 # kiểm (make gates, CI)
//	go run ./tools/sysboundary -base origin/dev
//	go run ./tools/sysboundary -list           # in mọi cạnh hiện có theo dạng baseline (chưa có mã D-xx)
//	go run ./tools/sysboundary -prune          # ghi lại baseline, chỉ BỎ mục lỗi thời (không bao giờ thêm)
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"
)

func main() {
	root := flag.String("root", ".", "gốc repo")
	cfgFile := flag.String("config", "tools/sysboundary/boundary.yaml", "cấu hình, tương đối gốc repo")
	baseFile := flag.String("baseline", "tools/sysboundary/baseline.yaml", "baseline, tương đối gốc repo")
	base := flag.String("base", "", "git ref: baseline không được lớn hơn baseline ở ref này")
	list := flag.Bool("list", false, "in mọi cạnh hiện có (dạng baseline) rồi thoát 0")
	prune := flag.Bool("prune", false, "bỏ mục baseline lỗi thời rồi ghi lại tệp")
	flag.Parse()
	os.Exit(run(os.Stdout, *root, *cfgFile, *baseFile, *base, *list, *prune))
}

func run(w io.Writer, root, cfgFile, baseFile, base string, list, prune bool) int {
	cfg, err := LoadConfig(filepath.Join(root, cfgFile))
	if err != nil {
		say(w, "%v\n", err)
		return 2
	}
	cur, err := Scan(root, cfg)
	if err != nil {
		say(w, "%v\n", err)
		return 2
	}
	if list {
		_, _ = w.Write(FormatBaseline(cur))
		return 0
	}
	bl, err := LoadBaseline(filepath.Join(root, baseFile))
	if err != nil {
		say(w, "%v\n", err)
		return 2
	}
	if prune {
		kept := Prune(bl, cur)
		if err := os.WriteFile(filepath.Join(root, baseFile), FormatBaseline(kept), 0o644); err != nil {
			say(w, "%v\n", err)
			return 2
		}
		say(w, "sysboundary: baseline %d → %d mục\n", len(bl), len(kept))
		bl = kept
	}
	problems := Compare(bl, cur)
	if base != "" {
		old, err := baselineAt(root, base, baseFile)
		if err != nil {
			say(w, "%v\n", err)
			return 2
		}
		if old != nil {
			problems = append(problems, Growth(old, bl)...)
		}
	}
	for _, p := range problems {
		say(w, "%v\n", p)
	}
	if len(problems) > 0 {
		say(w, "sysboundary: %d lỗi — quy tắc ở %s; hệ chỉ trao đổi với nhau qua lõi (hợp đồng _pub, sự kiện, cổng tích hợp)\n", len(problems), cfgFile)
		return 1
	}
	say(w, "sysboundary: %d cạnh chéo hệ, đúng baseline\n", len(cur))
	return 0
}

// LoadBaseline đọc baseline.yaml (thiếu tệp → rỗng).
func LoadBaseline(file string) ([]Coupling, error) {
	b, err := os.ReadFile(file)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return parseBaseline(b, file)
}

// refRe: mã cạnh của báo cáo rà soát #324 (một hoặc nhiều, cách nhau dấu cách).
var refRe = regexp.MustCompile(`^D-\d{2}( D-\d{2})*$`)

func parseBaseline(b []byte, name string) ([]Coupling, error) {
	var doc struct {
		Couplings []Coupling `yaml:"couplings"`
	}
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	seen := map[string]bool{}
	for _, c := range doc.Couplings {
		if c.Rule == "" || c.From == "" || c.To == "" {
			return nil, fmt.Errorf("%s: mục thiếu rule/from/to: %+v", name, c)
		}
		if !refRe.MatchString(c.Ref) {
			return nil, fmt.Errorf("%s: mục %s thiếu ref D-xx của báo cáo rà soát", name, c)
		}
		if seen[c.key()] {
			return nil, fmt.Errorf("%s: mục trùng: %s", name, c)
		}
		seen[c.key()] = true
	}
	return doc.Couplings, nil
}

// baselineAt: tệp chưa có ở ref là lần khởi tạo. Ref sai/không fetch được phải lỗi, không được âm thầm bỏ cổng chỉ
// giảm baseline.
func baselineAt(root, ref, file string) ([]Coupling, error) {
	cmd := exec.Command("git", "ls-tree", "--name-only", ref, "--", filepath.ToSlash(file))
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("không đọc được nhánh đích %s: %w", ref, err)
	}
	if strings.TrimSpace(string(out)) == "" {
		return nil, nil
	}
	cmd = exec.Command("git", "show", ref+":"+filepath.ToSlash(file))
	cmd.Dir = root
	b, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("không đọc được %s:%s: %w", ref, file, err)
	}
	return parseBaseline(b, ref+":"+file)
}

// Compare: cạnh mới (không có trong baseline) và mục baseline lỗi thời.
func Compare(baseline, cur []Coupling) []string {
	inBase := map[string]bool{}
	for _, c := range baseline {
		inBase[c.key()] = true
	}
	inCur := map[string]bool{}
	var out []string
	for _, c := range cur {
		inCur[c.key()] = true
		if !inBase[c.key()] {
			out = append(out, "MỚI    "+c.String())
		}
	}
	for _, c := range baseline {
		if !inCur[c.key()] {
			out = append(out, "LỖI THỜI "+c.String()+" ("+c.Ref+" đã gỡ — xóa khỏi baseline: go run ./tools/sysboundary -prune)")
		}
	}
	return out
}

// Growth: mục có trong baseline hiện tại mà baseline ở ref không có — baseline chỉ được co lại.
func Growth(old, now []Coupling) []string {
	had := map[string]bool{}
	for _, c := range old {
		had[c.key()] = true
	}
	var out []string
	for _, c := range now {
		if !had[c.key()] {
			out = append(out, "THÊM VÀO BASELINE "+c.String()+" (baseline chỉ được co lại — gỡ cạnh thay vì ghi nhận)")
		}
	}
	return out
}

// Prune giữ các mục baseline còn xảy ra (giữ nguyên ref).
func Prune(baseline, cur []Coupling) []Coupling {
	inCur := map[string]bool{}
	for _, c := range cur {
		inCur[c.key()] = true
	}
	var out []Coupling
	for _, c := range baseline {
		if inCur[c.key()] {
			out = append(out, c)
		}
	}
	sortCouplings(out)
	return out
}

const baselineHeader = `# Baseline của cổng sysboundary (NDC-MKG-BOUNDARY-GATE #325) — cạnh chéo hệ MKG/HTX/CGH/lõi ĐANG CÓ, mỗi mục ghi
# mã D-xx của báo cáo rà soát #324 (docs/kn/tach-he-thong/mkg-ranh-gioi-2026-11.md, mục 2). Quy tắc và xếp hệ:
# tools/sysboundary/boundary.yaml.
#
# CHỈ ĐƯỢC CO LẠI: cạnh mới làm hỏng cổng; mục lỗi thời cũng làm hỏng cổng (xóa bằng -prune trong cùng PR đã gỡ);
# CI chạy -base <nhánh đích> nên không thêm được mục mới. Gói gỡ: báo cáo #324 mục 4 (4.2…4.8).
# Import của D-02, D-08 (hệ → port lõi) đúng hướng mô hình nên không có mục import; phần khái niệm MKG trong lõi của
# D-02 là D-40, chỗ gốc lắp ráp nối nguồn HTX/CGH cho báo cáo lõi (D-08) là mục wire.
`

// FormatBaseline ghi baseline dạng một mục mỗi dòng (diff dễ đọc), đã sắp xếp.
func FormatBaseline(cs []Coupling) []byte {
	cs = append([]Coupling(nil), cs...)
	sortCouplings(cs)
	var b strings.Builder
	b.WriteString(baselineHeader)
	if len(cs) == 0 {
		b.WriteString("couplings: []\n")
		return []byte(b.String())
	}
	b.WriteString("couplings:\n")
	for _, c := range cs {
		fmt.Fprintf(&b, "  - {rule: %s, from: %s, to: %s, ref: %s}\n", c.Rule, yamlScalar(c.From), yamlScalar(c.To), yamlScalar(c.Ref))
	}
	return []byte(b.String())
}

func yamlScalar(s string) string {
	if s == "" {
		return `""`
	}
	out, err := yaml.Marshal(s)
	if err != nil {
		return fmt.Sprintf("%q", s)
	}
	v := strings.TrimSuffix(string(out), "\n")
	if strings.ContainsAny(v, "{}[],") && !strings.HasPrefix(v, "'") && !strings.HasPrefix(v, "\"") {
		return fmt.Sprintf("%q", s)
	}
	return v
}

func say(w io.Writer, format string, a ...any) { _, _ = fmt.Fprintf(w, format, a...) }
