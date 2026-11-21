package turns

// PresentationListDesigns, PresentationListLayouts and PresentationListIcons
// (electron/tools/presentation.ts): searches over fixed catalogs, no side
// effects. designCatalog.ts, layoutCatalog.ts and the sorted Lucide icon
// names are copied into presentation_catalog.json, pinned by
// electron/tools/presentationCatalog.go.test.ts with cases this file must
// answer alike. PresentationValidate reads the deck's state
// (internal/presentations/validate.go). The other six Presentation* tools stay in Node (pptx
// compile, LibreOffice, the vision model, JSZip, document extraction).

import (
	_ "embed"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/presentations"
)

//go:embed presentation_catalog.json
var presentationCatalogJSON []byte

type presDesign struct {
	idx      int
	id, name string
	keywords []string
	out      *jsjson.Object // {id, name, description, theme, design}
}

type presLayout struct {
	idx      int
	id, name string
	roles    []string
	keywords []string
	src      *jsjson.Object // the whole contract, in Node's key order
}

type presCatalog struct {
	designs []presDesign
	layouts []presLayout
	icons   []string
}

func presStrings(v any) []string {
	a, _ := v.([]any)
	out := make([]string, 0, len(a))
	for _, x := range a {
		s, _ := x.(string)
		out = append(out, s)
	}
	return out
}

var presentationCatalog = sync.OnceValue(func() *presCatalog {
	v, err := jsjson.Decode(presentationCatalogJSON)
	root, _ := v.(*jsjson.Object)
	if err != nil || root == nil {
		panic("turns: presentation_catalog.json: bad JSON")
	}
	c := &presCatalog{}
	ds, _ := root.Get("designs")
	for i, x := range ds.([]any) {
		o := x.(*jsjson.Object)
		out := jsjson.NewObject()
		for _, k := range []string{"id", "name", "description", "theme", "design"} {
			val, _ := o.Get(k)
			out.Set(k, val)
		}
		kw, _ := o.Get("keywords")
		c.designs = append(c.designs, presDesign{idx: i, id: o.GetString("id"), name: o.GetString("name"), keywords: presStrings(kw), out: out})
	}
	ls, _ := root.Get("layouts")
	for i, x := range ls.([]any) {
		o := x.(*jsjson.Object)
		roles, _ := o.Get("roles")
		kw, _ := o.Get("keywords")
		c.layouts = append(c.layouts, presLayout{idx: i, id: o.GetString("id"), name: o.GetString("name"), roles: presStrings(roles), keywords: presStrings(kw), src: o})
	}
	icons, _ := root.Get("icons")
	c.icons = presStrings(icons)
	return c
})

// presLower is String.prototype.toLowerCase for matching against ASCII and
// CJK catalog words: only A-Z change what can match. İ (→ "i̇") and the
// Kelvin sign (→ "k") are the code points JS lowercases into ASCII; a query
// with one goes to Node.
func presLower(s string) (string, bool) {
	if strings.ContainsAny(s, "İK") {
		return "", false
	}
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b), true
}

func presASCIIAlnum(c byte) bool { return 'a' <= c && c <= 'z' || '0' <= c && c <= '9' }

// presDesignTokens is designCatalog.ts queryTokens on a lowercased query:
// /[a-z0-9]+/g, then /[㐀-鿿]{2,}/g.
func presDesignTokens(norm string) []string {
	var latin, cjk []string
	for i := 0; i < len(norm); {
		if !presASCIIAlnum(norm[i]) {
			i++
			continue
		}
		j := i
		for j < len(norm) && presASCIIAlnum(norm[j]) {
			j++
		}
		latin = append(latin, norm[i:j])
		i = j
	}
	var run []rune
	flush := func() {
		if len(run) >= 2 {
			cjk = append(cjk, string(run))
		}
		run = run[:0]
	}
	for _, r := range norm {
		if r >= 0x3400 && r <= 0x9fff {
			run = append(run, r)
			continue
		}
		flush()
	}
	flush()
	return append(latin, cjk...)
}

func presContains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func presListDesigns(in *jsjson.Object) (any, bool) {
	query := in.GetString("query")
	limit := presLimit(in)
	c := presentationCatalog()
	picked := make([]presDesign, len(c.designs))
	copy(picked, c.designs)
	if jsTrim(query) != "" {
		norm, ok := presLower(query)
		if !ok {
			return nil, false
		}
		tokens := presDesignTokens(norm)
		score := make([]int, len(picked))
		for i, d := range picked {
			s := 0
			for _, kw := range d.keywords {
				k, _ := presLower(kw)
				if strings.Contains(norm, k) {
					if utf16Len(k) > 2 {
						s += 4
					} else {
						s += 2
					}
				}
				if presContains(tokens, k) {
					s += 3
				}
			}
			name, _ := presLower(d.name)
			if strings.Contains(norm, name) || strings.Contains(norm, d.id) {
				s += 20
			}
			score[i] = s
		}
		sort.SliceStable(picked, func(a, b int) bool { return score[picked[a].idx] > score[picked[b].idx] })
	}
	if limit < len(picked) {
		picked = picked[:limit]
	}
	designs := make([]any, 0, len(picked))
	for _, d := range picked {
		designs = append(designs, d.out)
	}
	return jsjson.Obj("designs", designs), true
}

func presLimit(in *jsjson.Object) int {
	v, _ := in.Get("limit")
	n, _ := v.(float64)
	return int(n)
}

// presToFixed3 is Number(v.toFixed(3)) for v >= 0: the double's exact value
// rounded to 3 places, a tie rounding up (strconv would round it to even).
func presToFixed3(v float64) float64 {
	r := new(big.Rat).SetFloat64(v)
	r.Mul(r, big.NewRat(1000, 1))
	r.Add(r, big.NewRat(1, 2))
	q := new(big.Int).Quo(r.Num(), r.Denom()) // floor, r > 0
	f, _ := strconv.ParseFloat(new(big.Rat).SetFrac(q, big.NewInt(1000)).FloatString(3), 64)
	return f
}

func presListLayouts(in *jsjson.Object) (any, bool) {
	query := in.GetString("query")
	role := in.GetString("role")
	standard := in.GetString("layout") == "standard"
	limit := presLimit(in)
	norm, ok := presLower(query)
	if !ok {
		return nil, false
	}
	c := presentationCatalog()
	picked := make([]presLayout, len(c.layouts))
	copy(picked, c.layouts)
	score := make([]int, len(picked))
	for i, l := range picked {
		s := 0
		if role != "" && presContains(l.roles, role) {
			s = 20
		}
		for _, kw := range l.keywords {
			k, _ := presLower(kw)
			if strings.Contains(norm, k) {
				if utf16Len(kw) > 2 {
					s += 4
				} else {
					s += 2
				}
			}
		}
		name, _ := presLower(l.name)
		if strings.Contains(norm, l.id) || strings.Contains(norm, name) {
			s += 30
		}
		score[i] = s
	}
	sort.SliceStable(picked, func(a, b int) bool { return score[picked[a].idx] > score[picked[b].idx] })
	if limit < len(picked) {
		picked = picked[:limit]
	}
	xScale := 10 / 13.333
	layouts := make([]any, 0, len(picked))
	for _, l := range picked {
		out := jsjson.NewObject()
		for _, k := range []string{"id", "name", "description", "roles", "visualWeight", "zones", "rules"} {
			v, _ := l.src.Get(k)
			if k == "zones" && standard {
				zs, _ := v.([]any)
				scaled := make([]any, 0, len(zs))
				for _, z := range zs {
					zo := z.(*jsjson.Object).Clone()
					for _, f := range []string{"x", "w"} {
						n, _ := zo.Get(f)
						x, _ := n.(float64)
						if x < 0 {
							return nil, false
						}
						zo.Set(f, presToFixed3(x*xScale))
					}
					scaled = append(scaled, zo)
				}
				v = scaled
			}
			out.Set(k, v)
		}
		layouts = append(layouts, out)
	}
	width := 13.333
	if standard {
		width = 10
	}
	return jsjson.Obj(
		"canvas", jsjson.Obj("width", width, "height", 7.5, "unit", "inches"),
		"layouts", layouts,
	), true
}

// presIconTokens is iconCatalog.ts tokens() on a lowercased string.
func presIconTokens(norm string) []string {
	return strings.FieldsFunc(norm, func(r rune) bool { return r >= 0x80 || !presASCIIAlnum(byte(r)) })
}

func presListIcons(in *jsjson.Object) (any, bool) {
	norm, ok := presLower(in.GetString("query"))
	if !ok {
		return nil, false
	}
	limit := presLimit(in)
	qt := presIconTokens(norm)
	type hit struct {
		name   string
		tokens []string
		score  int
	}
	var hits []hit
	for _, name := range presentationCatalog().icons {
		nt := presIconTokens(name)
		s := 1
		if len(qt) > 0 {
			s = 0
			for _, tok := range qt {
				switch {
				case name == tok:
					s += 100
				case strings.HasPrefix(name, tok):
					s += 40
				case presContains(nt, tok):
					s += 24
				case strings.Contains(name, tok):
					s += 10
				}
			}
		}
		if s > 0 {
			hits = append(hits, hit{name, nt, s})
		}
	}
	// Ties by name.localeCompare, which the catalog test checks agrees with
	// code-unit order on these names (and Node checks for its own locale
	// before handing the tool to Go).
	sort.SliceStable(hits, func(a, b int) bool {
		if hits[a].score != hits[b].score {
			return hits[a].score > hits[b].score
		}
		return hits[a].name < hits[b].name
	})
	if limit < len(hits) {
		hits = hits[:limit]
	}
	icons := make([]any, 0, len(hits))
	for _, h := range hits {
		kw := make([]any, 0, len(h.tokens))
		for _, t := range h.tokens {
			kw = append(kw, t)
		}
		icons = append(icons, jsjson.Obj("name", h.name, "keywords", kw))
	}
	return jsjson.Obj("icons", icons), true
}

// presentationRun answers a PresentationList* call; ok=false sends it to Node.
func presentationRun(kind string, in *jsjson.Object) (any, bool) {
	switch kind {
	case "PresentationListDesigns":
		return presListDesigns(in)
	case "PresentationListLayouts":
		return presListLayouts(in)
	case "PresentationListIcons":
		return presListIcons(in)
	}
	return nil, false
}

// presLayoutRoles is getPresentationLayout(key)?.roles.
func presLayoutRoles(key string) ([]string, bool) {
	for _, l := range presentationCatalog().layouts {
		if l.id == key {
			return l.roles, true
		}
	}
	return nil, false
}

// presentationValidateRun is PresentationValidate in the workspace root;
// ok is false for Node.
func presentationValidateRun(root string, in *jsjson.Object) (any, bool) {
	id, _ := in.Get("presentation_id")
	s, isStr := id.(string)
	if !isStr || !presUUID.MatchString(s) {
		return nil, false
	}
	txt, ok := presentations.Validate(root, s, presLayoutRoles)
	if !ok {
		return nil, false
	}
	v, err := jsjson.DecodeString(txt)
	if err != nil {
		return nil, false
	}
	return v, true
}
