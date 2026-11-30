// Lệnh eventgen sinh contracts/events/events_gen.go từ schema sự kiện nền tảng contracts/events/<type>.v<N>.json
// (gói NDC-MKG-EVENT-TYPES #326, báo cáo #324 D-03, D-04, D-24, D-25): mỗi schema một struct payload <Tên>V<N> có
// chú thích //ag:event và một hằng Event<Tên> mang tên sự kiện. Bên tiêu thụ giải payload bằng kiểu này thay vì
// import port của module phát — hệ khác (HTX, CGH, MKG) không phải dựa vào port của nhau chỉ để lấy kiểu sự kiện.
//
// Ánh xạ kiểu: string + format uuid → uuid.UUID; string khác (date, date-time, decimal dạng chuỗi) → string;
// integer → int; number → json.Number (không float, R-10); boolean → bool; array → slice; object có properties →
// struct lồng <Cha><Trường>; object chỉ additionalProperties → map[string]T. Trường nullable hoặc không bắt buộc
// → con trỏ (slice, map giữ nguyên); không bắt buộc thêm omitempty. Thứ tự trường theo schema.
//
// Chạy: go run ./tools/eventgen [-root .]. Test của gói này hỏng nếu tệp sinh lệch schema.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// OutFile là tệp sinh, tương đối thư mục schema.
const OutFile = "events_gen.go"

func main() {
	root := flag.String("root", ".", "gốc repo")
	flag.Parse()
	dir := filepath.Join(*root, "contracts", "events")
	src, err := Generate(dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if err := os.WriteFile(filepath.Join(dir, OutFile), src, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
}

var fileRe = regexp.MustCompile(`^((pf|mkg|vault|edge)\.[a-z_]+\.[a-z_]+\.[a-z_]+)\.v(\d+)\.json$`)

// node là phần JSON Schema mà bộ sinh dùng; properties giữ thứ tự khai.
type node struct {
	Types      []string
	Format     string
	Required   []string
	Props      []prop
	Items      *node
	Additional *node
}

type prop struct {
	name string
	n    *node
}

func (n *node) UnmarshalJSON(b []byte) error {
	var raw struct {
		Type                 json.RawMessage `json:"type"`
		Format               string          `json:"format"`
		Required             []string        `json:"required"`
		Properties           json.RawMessage `json:"properties"`
		Items                *node           `json:"items"`
		AdditionalProperties json.RawMessage `json:"additionalProperties"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	n.Format, n.Required, n.Items = raw.Format, raw.Required, raw.Items
	if len(raw.Type) > 0 {
		if raw.Type[0] == '[' {
			if err := json.Unmarshal(raw.Type, &n.Types); err != nil {
				return err
			}
		} else {
			var t string
			if err := json.Unmarshal(raw.Type, &t); err != nil {
				return err
			}
			n.Types = []string{t}
		}
	}
	if len(raw.AdditionalProperties) > 0 && raw.AdditionalProperties[0] == '{' {
		n.Additional = &node{}
		if err := json.Unmarshal(raw.AdditionalProperties, n.Additional); err != nil {
			return err
		}
	}
	if len(raw.Properties) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw.Properties))
	if _, err := dec.Token(); err != nil { // '{'
		return err
	}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return err
		}
		c := &node{}
		if err := dec.Decode(c); err != nil {
			return err
		}
		n.Props = append(n.Props, prop{name: t.(string), n: c})
	}
	return nil
}

// kind trả kiểu JSON (bỏ null) và cờ nullable; schema không khai kiểu → "".
func (n *node) kind() (string, bool, error) {
	var ks []string
	nullable := false
	for _, t := range n.Types {
		if t == "null" {
			nullable = true
			continue
		}
		ks = append(ks, t)
	}
	switch len(ks) {
	case 0:
		return "", nullable, nil
	case 1:
		return ks[0], nullable, nil
	}
	return "", false, fmt.Errorf("nhiều kiểu %v chưa hỗ trợ", n.Types)
}

type event struct {
	typ, file string
	version   int
	schema    *node
}

type gen struct {
	out      bytes.Buffer
	nested   bytes.Buffer
	names    map[string]string // tên Go → nơi sinh (bắt trùng)
	usesUUID bool
	usesJSON bool
}

// Generate đọc mọi schema trong dir và trả mã nguồn đã gofmt của events_gen.go.
func Generate(dir string) ([]byte, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}
	var evs []event
	for _, f := range files {
		base := filepath.Base(f)
		if strings.HasPrefix(base, "envelope.") {
			continue
		}
		m := fileRe.FindStringSubmatch(base)
		if m == nil {
			return nil, fmt.Errorf("%s: tên tệp không theo <vùng>.<module>.<thực thể>.<động từ>.v<N>.json", base)
		}
		raw, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		s := &node{}
		if err := json.Unmarshal(raw, s); err != nil {
			return nil, fmt.Errorf("%s: %w", base, err)
		}
		v, _ := strconv.Atoi(m[3])
		evs = append(evs, event{typ: m[1], file: base, version: v, schema: s})
	}
	sort.Slice(evs, func(i, j int) bool {
		if evs[i].typ != evs[j].typ {
			return evs[i].typ < evs[j].typ
		}
		return evs[i].version < evs[j].version
	})

	g := &gen{names: map[string]string{}}
	g.out.WriteString("// Tên sự kiện (không phiên bản).\nconst (\n")
	for i, e := range evs {
		if i > 0 && evs[i-1].typ == e.typ {
			continue
		}
		c := "Event" + eventName(e.typ)
		if err := g.claim(c, e.file); err != nil {
			return nil, err
		}
		fmt.Fprintf(&g.out, "\t%s = %q\n", c, e.typ)
	}
	g.out.WriteString(")\n")
	for _, e := range evs {
		name := fmt.Sprintf("%sV%d", eventName(e.typ), e.version)
		if err := g.claim(name, e.file); err != nil {
			return nil, err
		}
		fmt.Fprintf(&g.out, "\n// %s là payload của %s v%d (contracts/events/%s).\n//\n//ag:event %s v%d\n",
			name, e.typ, e.version, e.file, e.typ, e.version)
		body, err := g.structBody(name, e.schema, e.file)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", e.file, err)
		}
		fmt.Fprintf(&g.out, "type %s %s\n", name, body)
	}

	var src bytes.Buffer
	src.WriteString("// Code generated by tools/eventgen from contracts/events/*.json. DO NOT EDIT.\n\npackage events\n\n")
	var imps []string
	if g.usesJSON {
		imps = append(imps, `"encoding/json"`)
	}
	if g.usesUUID {
		imps = append(imps, `"github.com/google/uuid"`)
	}
	if len(imps) > 0 {
		src.WriteString("import (\n\t" + strings.Join(imps, "\n\n\t") + "\n)\n\n")
	}
	src.Write(g.out.Bytes())
	src.Write(g.nested.Bytes())
	return format.Source(src.Bytes())
}

func (g *gen) claim(name, file string) error {
	if prev, ok := g.names[name]; ok {
		return fmt.Errorf("%s: tên Go %s trùng với %s", file, name, prev)
	}
	g.names[name] = file
	return nil
}

func (g *gen) structBody(owner string, n *node, file string) (string, error) {
	var b strings.Builder
	b.WriteString("struct {\n")
	seen := map[string]bool{}
	for _, p := range n.Props {
		f := camel(p.name)
		if seen[f] {
			return "", fmt.Errorf("%s: trường %s trùng tên Go %s", owner, p.name, f)
		}
		seen[f] = true
		required := slices.Contains(n.Required, p.name)
		t, err := g.goType(owner+f, p.n, !required, file)
		if err != nil {
			return "", fmt.Errorf("%s.%s: %w", owner, p.name, err)
		}
		tag := p.name
		if !required {
			tag += ",omitempty"
		}
		fmt.Fprintf(&b, "\t%s %s `json:%q`\n", f, t, tag)
	}
	b.WriteString("}")
	return b.String(), nil
}

// goType trả kiểu Go của nút; optional = trường không bắt buộc (con trỏ như nullable).
func (g *gen) goType(name string, n *node, optional bool, file string) (string, error) {
	k, nullable, err := n.kind()
	if err != nil {
		return "", err
	}
	ptr := nullable || optional
	var t string
	switch k {
	case "string":
		t = "string"
		if n.Format == "uuid" {
			t, g.usesUUID = "uuid.UUID", true
		}
	case "integer":
		t = "int"
	case "number":
		t, g.usesJSON = "json.Number", true
	case "boolean":
		t = "bool"
	case "array":
		el := "json.RawMessage"
		if n.Items != nil {
			if el, err = g.goType(name, n.Items, false, file); err != nil {
				return "", err
			}
		} else {
			g.usesJSON = true
		}
		return "[]" + el, nil
	case "object":
		switch {
		case len(n.Props) > 0:
			if err := g.claim(name, file); err != nil {
				return "", err
			}
			body, err := g.structBody(name, n, file)
			if err != nil {
				return "", err
			}
			fmt.Fprintf(&g.nested, "\n// %s là object lồng trong payload (contracts/events/%s).\ntype %s %s\n", name, file, name, body)
			t = name
		case n.Additional != nil:
			v, err := g.goType(name, n.Additional, false, file)
			if err != nil {
				return "", err
			}
			return "map[string]" + v, nil
		default:
			g.usesJSON = true
			return "map[string]json.RawMessage", nil
		}
	case "":
		g.usesJSON = true
		return "json.RawMessage", nil
	default:
		return "", fmt.Errorf("kiểu %q chưa hỗ trợ", k)
	}
	if ptr {
		return "*" + t, nil
	}
	return t, nil
}

// eventName: pf.geo.plot_boundary.recorded → GeoPlotBoundaryRecorded; vùng khác pf giữ tiền tố (MKGHub…).
func eventName(typ string) string {
	return camel(strings.TrimPrefix(typ, "pf."))
}

var initialisms = map[string]string{
	"id": "ID", "ids": "IDs", "gps": "GPS", "mst": "MST", "sha256": "SHA256", "mkg": "MKG", "htx": "HTX",
	"cnts": "CNTS", "knqg": "KNQG", "mrv": "MRV", "sop": "SOP", "url": "URL", "api": "API",
}

func camel(s string) string {
	var b strings.Builder
	for _, w := range strings.FieldsFunc(s, func(r rune) bool { return r == '_' || r == '.' }) {
		if up, ok := initialisms[w]; ok {
			b.WriteString(up)
			continue
		}
		b.WriteString(strings.ToUpper(w[:1]) + w[1:])
	}
	return b.String()
}
