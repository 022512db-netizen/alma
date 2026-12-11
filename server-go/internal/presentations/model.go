package presentations

// model.go is presentationModel (electron/go-media-bridge.ts) with
// findPresentationStateByOutputPath (electron/presentations/store.ts) and
// buildPresentationElementModels (electron/presentations/model.ts): the
// durable state behind a .pptx path, read from
// <root>/.alma/presentations/<id>/presentation.json, and its element
// model. Upsert, render and review stay in Node.
//
// localModel answers only when Go reads every file the way Node would; on
// any doubt (a file Go cannot parse or that fails Go's schema check but
// could match, a lone surrogate, more than 500 entries, a tie Node breaks
// by directory order, a label cut inside a surrogate pair, a chart point
// without a value) it reports !ok and the request goes to Node.

import (
	"bytes"
	"errors"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// ModelEnv keeps POST /api/presentations/model's lookup in Node.
const ModelEnv = "ALMA_NODE_PRESENTATION_MODEL"

type loadStatus int

const (
	loadSkip  loadStatus = iota // Node ignores this state (missing, or not for this path)
	loadMatch                   // a valid state for this path
	loadDefer                   // Go cannot tell what Node would do
)

// simpleSegment is a directory name path.join keeps as one segment (on
// Windows a backslash separates too).
func simpleSegment(s string) bool {
	return s != "" && s != "." && s != ".." && !strings.ContainsAny(s, "/\x00") &&
		(runtime.GOOS != "windows" || !strings.ContainsRune(s, '\\'))
}

func hasLoneSurrogateEscape(b []byte) bool {
	s := bytes.ToLower(b)
	for _, p := range []string{`\ud8`, `\ud9`, `\uda`, `\udb`, `\udc`, `\udd`, `\ude`, `\udf`} {
		if bytes.Contains(s, []byte(p)) {
			return true
		}
	}
	return false
}

// load is loadPresentationState plus the outputPath match.
func load(root, name, resolved string) (*jsonx.Object, loadStatus) {
	raw, err := os.ReadFile(filepath.Join(root, ".alma", "presentations", name, "presentation.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, loadSkip
	}
	if err != nil || !utf8.Valid(raw) || hasLoneSurrogateEscape(raw) {
		return nil, loadDefer
	}
	v, err := jsonx.Parse(raw)
	if err != nil {
		return nil, loadDefer
	}
	o, isObj := jsonx.AsObject(v)
	if !isObj {
		return nil, loadSkip // zod rejects it: ignored
	}
	out, isStr := o.Val("outputPath").(string)
	if !isStr {
		return nil, loadSkip // invalid: ignored
	}
	if r, ok := resolveIn(root, out); !ok {
		return nil, loadDefer
	} else if r != resolved {
		return nil, loadSkip // valid for another path: ignored
	}
	if !presentationOK(o) {
		return nil, loadDefer
	}
	return o, loadMatch
}

func revision(o *jsonx.Object) float64 {
	r, _ := o.Val("revision").(float64)
	return r
}

func slideCount(o *jsonx.Object) int { return len(o.Val("slides").([]any)) }

// localModel is presentationModel(root, resolved, presentationId) for an
// absolute, clean root and resolved path.
func localModel(root, resolved string, presentationID any) (any, bool) {
	if id, isStr := presentationID.(string); isStr && id != "" {
		if !simpleSegment(id) {
			return nil, false
		}
		spec, st := load(root, id, resolved)
		switch st {
		case loadDefer:
			return nil, false
		case loadMatch:
			return buildModel(root, spec)
		}
	}
	// A non-string presentationId makes path.join throw, which Node catches
	// and falls through: the same as no id.
	entries, err := os.ReadDir(filepath.Join(root, ".alma", "presentations"))
	if err != nil {
		if len(entries) > 0 {
			return nil, false
		}
		return nil, true
	}
	if len(entries) > 500 {
		return nil, false // entries.slice(0, 500) in readdir order
	}
	var latest *jsonx.Object
	var lu int64
	ties := false
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		spec, st := load(root, e.Name(), resolved)
		if st == loadDefer {
			return nil, false
		}
		if st != loadMatch {
			continue
		}
		u, _ := datetimeMS(spec.Val("updatedAt"))
		if latest == nil {
			latest, lu, ties = spec, u, false
			continue
		}
		lr, r := revision(latest), revision(spec)
		ln, n := slideCount(latest), slideCount(spec)
		switch {
		case u > lu || u == lu && r > lr || u == lu && r == lr && n > ln:
			latest, lu, ties = spec, u, false
		case u == lu && r == lr && n == ln:
			ties = true // the first in readdir order wins in Node
		}
	}
	if ties {
		return nil, false
	}
	if latest == nil {
		return nil, true
	}
	return buildModel(root, latest)
}

func buildModel(root string, spec *jsonx.Object) (any, bool) {
	id := spec.Val("id").(string)
	if !simpleSegment(id) {
		return nil, false // path.relative of a path.join Go does not mirror
	}
	layout, ok := spec.Val("layout").(string)
	if !ok {
		layout = "wide"
	}
	out := jsonx.NewObject()
	out.Set("id", id)
	out.Set("revision", revision(spec))
	out.Set("title", spec.Val("title"))
	out.Set("layout", layout)
	out.Set("statePath", filepath.Join(".alma", "presentations", id, "presentation.json"))
	slides := spec.Val("slides").([]any)
	outSlides := make([]any, 0, len(slides))
	for i, s := range slides {
		so := s.(*jsonx.Object)
		els, ok := elementModels(so.Val("elements").([]any))
		if !ok {
			return nil, false
		}
		m := jsonx.NewObject()
		m.Set("id", so.Val("id"))
		m.Set("index", float64(i))
		m.Set("elements", els)
		outSlides = append(outSlides, m)
	}
	out.Set("slides", outSlides)
	return out, true
}

// slice16 is s.slice(0, n) in UTF-16 units; !ok when the cut would split
// a surrogate pair (JS would keep the lone high surrogate).
func slice16(s string, n int) (string, bool) {
	units := 0
	for i, r := range s {
		w := utf16.RuneLen(r)
		if units+w > n {
			return s[:i], units == n
		}
		units += w
	}
	return s, true
}

func str(o *jsonx.Object, k string) string { s, _ := o.Val(k).(string); return s }

func upperHex(v any) any {
	if s, ok := v.(string); ok {
		return strings.ToUpper(s)
	}
	return v
}

// label is labelFor.
func label(e *jsonx.Object) (string, bool) {
	switch t := str(e, "type"); t {
	case "text":
		s := str(e, "text")
		if s == "" {
			if runs, ok := e.Val("runs").([]any); ok {
				var b strings.Builder
				for _, r := range runs {
					b.WriteString(str(r.(*jsonx.Object), "text"))
				}
				s = b.String()
			}
		}
		if s == "" {
			s = "Text"
		}
		return slice16(jsonx.TrimJS(s), 80)
	case "image", "svg", "diagram", "icon", "math", "qr":
		return slice16(str(e, "altText"), 80)
	case "chart":
		s := str(e, "title")
		if s == "" {
			s = str(e, "chartType") + " chart"
		}
		return slice16(s, 80)
	case "table":
		row := e.Val("rows").([]any)[0].([]any)
		parts := make([]string, len(row))
		for i, c := range row {
			parts[i] = c.(string)
		}
		s := strings.Join(parts, " · ")
		if s == "" {
			s = "Table"
		}
		return slice16(s, 80)
	case "code":
		l := str(e, "language")
		if l == "" {
			l = "Code"
		}
		return l + " block", true
	case "shape":
		return str(e, "shape"), true
	}
	return "Element", true
}

func finite(x float64) bool { return !math.IsNaN(x) && !math.IsInf(x, 0) }

// elementModels is buildPresentationElementModels. Products are wrapped
// in float64() so the compiler cannot fuse them into FMAs (arm64), which
// JavaScript never does.
func elementModels(elements []any) ([]any, bool) {
	out := make([]any, 0, len(elements))
	for _, el := range elements {
		e := el.(*jsonx.Object)
		lab, ok := label(e)
		if !ok {
			return nil, false
		}
		id := str(e, "id")
		x, y := e.Val("x").(float64), e.Val("y").(float64)
		w, h := e.Val("w").(float64), e.Val("h").(float64)
		z, _ := e.Val("zIndex").(float64)
		parent := jsonx.NewObject()
		parent.Set("id", id)
		parent.Set("type", str(e, "type"))
		parent.Set("label", lab)
		parent.Set("x", x)
		parent.Set("y", y)
		parent.Set("w", w)
		parent.Set("h", h)
		parent.Set("zIndex", z)
		out = append(out, parent)
		ct := str(e, "chartType")
		if str(e, "type") != "chart" || ct != "column" && ct != "bar" {
			continue
		}
		cats := e.Val("categories").([]any)
		series := e.Val("series").([]any)
		categoryCount, seriesCount := float64(len(cats)), float64(len(series))
		lo, hi := 0.0, 0.0
		for _, s := range series {
			vals := s.(*jsonx.Object).Val("values").([]any)
			if len(vals) < len(cats) {
				return nil, false // series.values[pointIndex] is undefined
			}
			for _, v := range vals {
				lo = math.Min(lo, v.(float64))
				hi = math.Max(hi, v.(float64))
			}
		}
		minimum := lo
		if v, has := e.Get("valueAxisMin"); has {
			minimum = v.(float64)
		}
		maximum := float64(hi * 1.1)
		if v, has := e.Get("valueAxisMax"); has {
			maximum = v.(float64)
		}
		valueRange := math.Max(0.0001, maximum-minimum)
		fraction := func(v float64) float64 { return (v - minimum) / valueRange }
		isColumn := ct == "column"
		for si, s := range series {
			so := s.(*jsonx.Object)
			name := str(so, "name")
			vals := so.Val("values").([]any)
			pointColors, hasPC := so.Val("pointColors").([]any)
			for pi, c := range cats {
				category := c.(string)
				value := vals[pi].(float64)
				var plotX, plotW, plotH float64
				if isColumn {
					plotX = x + float64(w*0.08)
					plotW = float64(w * 0.88)
					plotH = float64(h * 0.75)
				} else {
					plotX = x + float64(w*0.14)
					plotW = float64(w * 0.8)
					plotH = float64(h * 0.82)
				}
				plotY := y + float64(h*0.07)
				span := plotH
				if isColumn {
					span = plotW
				}
				groupSize := span / categoryCount
				pointSize := float64(groupSize*0.76) / seriesCount
				groupOffset := float64(groupSize*0.12) + float64(float64(si)*pointSize)
				baseline := fraction(0)
				pf := fraction(value)
				valueStart := math.Min(baseline, pf)
				valueSize := math.Max(0.015, math.Abs(pf-baseline))
				var px, py, pw, ph float64
				if isColumn {
					px = plotX + float64(float64(pi)*groupSize) + groupOffset
					py = plotY + float64(plotH*(1-math.Max(baseline, pf)))
					pw = pointSize
					ph = float64(plotH * valueSize)
				} else {
					px = plotX + float64(plotW*valueStart)
					py = plotY + float64(float64(pi)*groupSize) + groupOffset
					pw = float64(plotW * valueSize)
					ph = pointSize
				}
				if !finite(px) || !finite(py) || !finite(pw) || !finite(ph) {
					return nil, false
				}
				pointID := id + "::series-" + jsonx.ToString(float64(si)) + "::point-" + jsonx.ToString(float64(pi))
				p := jsonx.NewObject()
				p.Set("id", pointID)
				p.Set("type", "chart-point")
				p.Set("label", name+" · "+category+": "+jsonx.ToString(value))
				p.Set("x", px)
				p.Set("y", py)
				p.Set("w", pw)
				p.Set("h", ph)
				p.Set("zIndex", z+0.5)
				p.Set("parentElementId", id)
				cp := jsonx.NewObject()
				cp.Set("chartElementId", id)
				cp.Set("seriesIndex", float64(si))
				cp.Set("pointIndex", float64(pi))
				cp.Set("seriesName", name)
				cp.Set("category", category)
				cp.Set("value", value)
				if v, has := so.Get("color"); has {
					cp.Set("seriesColor", upperHex(v))
				}
				if hasPC && pi < len(pointColors) {
					cp.Set("pointColor", upperHex(pointColors[pi]))
				}
				p.Set("chartPoint", cp)
				out = append(out, p)
			}
		}
	}
	return out, true
}
