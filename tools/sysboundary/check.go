package main

import (
	"bufio"
	"fmt"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Các quy tắc (mô tả ở boundary.yaml).
const (
	RuleImport = "import"
	RuleSQL    = "sql"
	RuleView   = "view"
	RuleWire   = "wire"
	RuleName   = "name"
)

// Core là tên hệ lõi dùng chung: mọi hệ được dựa vào lõi, lõi không dựa vào hệ nào.
const Core = "core"

// Config là boundary.yaml.
type Config struct {
	Systems          map[string][]string `yaml:"systems"`
	OutOfScope       []string            `yaml:"out_of_scope"`
	CompositionRoots []string            `yaml:"composition_roots"`
	ForeignNames     map[string]string   `yaml:"foreign_names"`
	MigrationsRoot   string              `yaml:"migrations_root"`
}

// Coupling là một cạnh chéo hệ. Khóa so khớp baseline: (Rule, From, To). Ref là mã D-xx của báo cáo rà soát, chỉ có
// trong baseline.
type Coupling struct {
	Rule string `yaml:"rule"`
	From string `yaml:"from"`
	To   string `yaml:"to"`
	Ref  string `yaml:"ref"`
}

func (c Coupling) key() string { return c.Rule + "|" + c.From + "|" + c.To }

func (c Coupling) String() string { return c.Rule + ": " + c.From + " -> " + c.To }

// LoadConfig đọc tệp cấu hình.
func LoadConfig(file string) (*Config, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var c Config
	if err := yaml.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	if len(c.Systems[Core]) == 0 {
		return nil, fmt.Errorf("%s: systems.%s rỗng", file, Core)
	}
	for n, s := range c.ForeignNames {
		if _, ok := c.Systems[s]; !ok || s == Core {
			return nil, fmt.Errorf("%s: foreign_names.%s trỏ tới hệ không có: %s", file, n, s)
		}
	}
	return &c, nil
}

type checker struct {
	root     string
	cfg      *Config
	modPath  string
	schemaOf map[string]string          // schema → thư mục module
	views    map[string]map[string]bool // view schema.tên → quan hệ nó đọc trực tiếp (tên hiện tại)
	out      map[string]Coupling
}

// Scan quét repo ở root và trả mọi cạnh chéo hệ hiện có (đã sắp xếp).
func Scan(root string, cfg *Config) ([]Coupling, error) {
	c := &checker{root: root, cfg: cfg, views: map[string]map[string]bool{}, out: map[string]Coupling{}}
	var err error
	if c.modPath, err = modulePath(root); err != nil {
		return nil, err
	}
	if c.schemaOf, err = schemaOwners(root); err != nil {
		return nil, err
	}
	for _, s := range []func() error{c.scanMigrations, c.scanGo} {
		if err := s(); err != nil {
			return nil, err
		}
	}
	res := make([]Coupling, 0, len(c.out))
	for _, v := range c.out {
		res = append(res, v)
	}
	sortCouplings(res)
	return res, nil
}

func sortCouplings(cs []Coupling) {
	sort.Slice(cs, func(i, j int) bool { return cs[i].key() < cs[j].key() })
}

func (c *checker) add(rule, from, to string) {
	k := Coupling{Rule: rule, From: from, To: to}
	c.out[k.key()] = k
}

// forbidden: hệ from không được dựa vào hệ to — hệ khác nhau và to không phải lõi.
func forbidden(from, to string) bool { return to != "" && to != Core && from != "" && to != from }

// system trả hệ của thư mục module ("" nếu ngoài phạm vi); module chưa xếp hệ là lỗi.
func (c *checker) system(mod string) (string, error) {
	if under(mod, c.cfg.OutOfScope) {
		return "", nil
	}
	best, sys := "", ""
	for s, dirs := range c.cfg.Systems {
		for _, d := range dirs {
			if (mod == d || strings.HasPrefix(mod, d+"/")) && len(d) > len(best) {
				best, sys = d, s
			}
		}
	}
	if sys == "" {
		return "", fmt.Errorf("module %s chưa xếp hệ — thêm vào systems ở tools/sysboundary/boundary.yaml", mod)
	}
	return sys, nil
}

// schemaSystem: hệ chủ của schema ("" nếu schema không có chủ hoặc chủ ngoài phạm vi).
func (c *checker) schemaSystem(schema string) (string, error) {
	mod, ok := c.schemaOf[schema]
	if !ok {
		return "", nil
	}
	return c.system(mod)
}

func modulePath(root string) (string, error) {
	f, err := os.Open(filepath.Join(root, "go.mod"))
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	s := bufio.NewScanner(f)
	for s.Scan() {
		if m, ok := strings.CutPrefix(strings.TrimSpace(s.Text()), "module "); ok {
			return strings.TrimSpace(m), nil
		}
	}
	return "", fmt.Errorf("go.mod: không thấy dòng module")
}

// schemaOwners đọc owns_schema của mọi module.yaml dưới internal/ → schema → thư mục module.
func schemaOwners(root string) (map[string]string, error) {
	out := map[string]string{}
	err := filepath.WalkDir(filepath.Join(root, "internal"), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && skipDir(d.Name()) {
			return filepath.SkipDir
		}
		if d.IsDir() || d.Name() != "module.yaml" {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		var m struct {
			OwnsSchema []string `yaml:"owns_schema"`
		}
		if err := yaml.Unmarshal(b, &m); err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		dir := rel(root, filepath.Dir(p))
		for _, s := range m.OwnsSchema {
			out[s] = dir
		}
		return nil
	})
	return out, err
}

func skipDir(name string) bool {
	return name == "testdata" || name == "node_modules" || name == "vendor" || strings.HasPrefix(name, ".")
}

func rel(root, p string) string {
	r, err := filepath.Rel(root, p)
	if err != nil {
		return filepath.ToSlash(p)
	}
	return filepath.ToSlash(r)
}

func under(p string, dirs []string) bool {
	for _, d := range dirs {
		if p == d || strings.HasPrefix(p, d+"/") {
			return true
		}
	}
	return false
}

// moduleDir trả thư mục module chứa package dir (internal/<vùng>/<module>) hoặc "" nếu không thuộc module nghiệp vụ.
func moduleDir(dir string) string {
	parts := strings.Split(dir, "/")
	if len(parts) >= 3 && parts[0] == "internal" {
		switch parts[1] {
		case "platform", "mkg", "vault", "kn":
			return strings.Join(parts[:3], "/")
		}
	}
	return ""
}

var (
	sqlRefRe       = regexp.MustCompile(`\b([a-z][a-z0-9_]*)\.([a-z_][a-z0-9_]*)\b(-?)`)
	sqlLineComment = regexp.MustCompile(`--[^\n]*`)
	// Câu lệnh migration ảnh hưởng tới việc view đọc gì: tạo view (thân tới dấu ; đầu tiên), xóa view, chuyển bảng
	// sang schema khác (W3.3: view bám OID nên đi theo bảng).
	viewStmtRe = regexp.MustCompile(`(?s)\bcreate\s+(?:or\s+replace\s+)?(?:materialized\s+)?view\s+(?:if\s+not\s+exists\s+)?([a-z_][a-z0-9_]*\.[a-z_][a-z0-9_]*)([^;]*)` +
		`|\bdrop\s+(?:materialized\s+)?view\s+(?:if\s+exists\s+)?([a-z_][a-z0-9_]*\.[a-z_][a-z0-9_]*)` +
		`|\balter\s+table\s+(?:if\s+exists\s+)?(?:only\s+)?([a-z_][a-z0-9_]*)\.([a-z_][a-z0-9_]*)\s+set\s+schema\s+([a-z_][a-z0-9_]*)`)
)

// refs: tham chiếu schema.đối_tượng tới schema có chủ là module; bỏ "schema.x-…" (mã nguồn kiểu "pf_forms.bm-04").
func (c *checker) refs(text string) []string {
	var out []string
	for _, m := range sqlRefRe.FindAllStringSubmatch(text, -1) {
		if _, ok := c.schemaOf[m[1]]; ok && m[3] == "" {
			out = append(out, m[1]+"."+m[2])
		}
	}
	return out
}

// scanMigrations đi qua migration từng cụm theo thứ tự tên tệp, dựng view → quan hệ nó đọc (đã theo SET SCHEMA), rồi
// ghi cạnh view: view của hệ này đọc quan hệ của hệ cấm.
func (c *checker) scanMigrations() error {
	if c.cfg.MigrationsRoot == "" {
		return nil
	}
	base := filepath.Join(c.root, c.cfg.MigrationsRoot)
	var files []string
	err := filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(p, ".up.sql") {
			files = append(files, p)
		}
		return nil
	})
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	sort.Strings(files) // cùng cụm nằm liền nhau; trong cụm, tên tệp là thứ tự áp dụng
	for _, p := range files {
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		sql := strings.ToLower(sqlLineComment.ReplaceAllString(string(b), ""))
		for _, m := range viewStmtRe.FindAllStringSubmatch(sql, -1) {
			switch {
			case m[1] != "":
				set := map[string]bool{}
				for _, r := range c.refs(m[2]) {
					if r != m[1] {
						set[r] = true
					}
				}
				c.views[m[1]] = set
			case m[3] != "":
				delete(c.views, m[3])
			default:
				from, to := m[4]+"."+m[5], m[6]+"."+m[5]
				if set, ok := c.views[from]; ok { // ALTER TABLE áp cả cho view: chính view chuyển schema (#322)
					delete(c.views, from)
					c.views[to] = set
				}
				for _, set := range c.views {
					if set[from] {
						delete(set, from)
						set[to] = true
					}
				}
			}
		}
	}
	for v, set := range c.views {
		vs, err := c.schemaSystem(strings.SplitN(v, ".", 2)[0])
		if err != nil {
			return err
		}
		for r := range set {
			rs, err := c.schemaSystem(strings.SplitN(r, ".", 2)[0])
			if err != nil {
				return err
			}
			if forbidden(vs, rs) {
				c.add(RuleView, v, r)
			}
		}
	}
	return nil
}

// relSystems: hệ chủ của quan hệ r, cộng hệ của mọi bảng mà r đọc nếu r là view (đọc view lõi đang công bố dữ liệu
// HTX vẫn là đọc dữ liệu HTX).
func (c *checker) relSystems(r string, seen map[string]bool, out map[string]bool) error {
	if seen[r] {
		return nil
	}
	seen[r] = true
	s, err := c.schemaSystem(strings.SplitN(r, ".", 2)[0])
	if err != nil {
		return err
	}
	out[s] = true
	for b := range c.views[r] {
		if err := c.relSystems(b, seen, out); err != nil {
			return err
		}
	}
	return nil
}

// scanGo: mã Go không phải kiểm thử dưới internal/ (module) và gốc lắp ráp.
func (c *checker) scanGo() error {
	for _, r := range append([]string{"internal"}, c.cfg.CompositionRoots...) {
		base := filepath.Join(c.root, r)
		if _, err := os.Stat(base); err != nil {
			continue
		}
		err := filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if skipDir(d.Name()) {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return nil
			}
			return c.goFile(p)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (c *checker) goFile(p string) error {
	file := rel(c.root, p)
	dir := path.Dir(file)
	root := under(dir, c.cfg.CompositionRoots)
	mod := moduleDir(dir)
	if mod == "" && !root {
		return nil // internal/shared… — không phải module nghiệp vụ
	}
	src, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, p, src, parser.SkipObjectResolution)
	if err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	if root {
		return c.wire(file, f)
	}
	sys, err := c.system(mod)
	if err != nil || sys == "" {
		return err
	}
	for _, im := range f.Imports {
		ip, _ := strconv.Unquote(im.Path.Value)
		target, ok := strings.CutPrefix(ip, c.modPath+"/")
		if !ok {
			continue
		}
		tm := moduleDir(target)
		if tm == "" || tm == mod {
			continue
		}
		ts, err := c.system(tm)
		if err != nil {
			return err
		}
		if forbidden(sys, ts) {
			c.add(RuleImport, file, target)
		}
	}
	for _, name := range topLevelNames(f) {
		c.name(sys, file, name)
	}
	// Chuỗi (không chú thích) — nơi SQL và tên vai/loại cấp quyền sống.
	var s scanner.Scanner
	tf := fset.AddFile(file+"#lit", -1, len(src))
	s.Init(tf, src, nil, 0)
	for {
		_, tok, lit := s.Scan()
		if tok == token.EOF {
			break
		}
		if tok != token.STRING {
			continue
		}
		v, err := strconv.Unquote(lit)
		if err != nil {
			v = lit
		}
		c.name(sys, file, v)
		for _, r := range c.refs(v) {
			systems := map[string]bool{}
			if err := c.relSystems(r, map[string]bool{}, systems); err != nil {
				return err
			}
			for rs := range systems {
				if forbidden(sys, rs) {
					c.add(RuleSQL, file, r)
					break
				}
			}
		}
	}
	return nil
}

// name: tên khái niệm riêng của một hệ (foreign_names) xuất hiện ở module hệ khác.
func (c *checker) name(sys, file, s string) {
	if owner, ok := c.cfg.ForeignNames[s]; ok && owner != sys {
		c.add(RuleName, file, s)
	}
}

// wire: tệp gốc lắp ráp import module của từ hai hệ không phải lõi trở lên — nơi ghép trong tiến trình giữa các hệ.
func (c *checker) wire(file string, f *ast.File) error {
	set := map[string]bool{}
	for _, im := range f.Imports {
		ip, _ := strconv.Unquote(im.Path.Value)
		target, ok := strings.CutPrefix(ip, c.modPath+"/")
		if !ok || moduleDir(target) == "" {
			continue
		}
		s, err := c.system(moduleDir(target))
		if err != nil {
			return err
		}
		if s != "" && s != Core {
			set[s] = true
		}
	}
	if len(set) < 2 {
		return nil
	}
	systems := make([]string, 0, len(set))
	for s := range set {
		systems = append(systems, s)
	}
	sort.Strings(systems)
	c.add(RuleWire, file, strings.Join(systems, "+"))
	return nil
}

// topLevelNames: tên khai báo cấp gói (func, type, const, var).
func topLevelNames(f *ast.File) []string {
	var out []string
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			out = append(out, d.Name.Name)
		case *ast.GenDecl:
			for _, s := range d.Specs {
				switch s := s.(type) {
				case *ast.TypeSpec:
					out = append(out, s.Name.Name)
				case *ast.ValueSpec:
					for _, n := range s.Names {
						out = append(out, n.Name)
					}
				}
			}
		}
	}
	return out
}
