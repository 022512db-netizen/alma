package presentations

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// deck is a minimal valid presentation.json; edit patches it.
func deck(id, out, updated string, edit func(o *jsonx.Object)) string {
	v, err := jsonx.Parse([]byte(`{"version":1,"revision":2,"id":"` + id + `","title":"T","outputPath":"` + strings.ReplaceAll(out, `\`, `\\`) + `","assetBasePath":".",
		"theme":{"name":"t"},"story":{"audience":"a","purpose":"p","coreMessage":"m","narrative":["x"]},
		"design":{"visualDirection":"v","imageDirection":"i"},
		"slides":[{"id":"s1","layoutKey":"k","elements":[{"type":"text","id":"t1","x":0,"y":0,"w":1,"h":1,"text":"  hi  "}]}],
		"createdAt":"2026-01-01T00:00:00Z","updatedAt":"` + updated + `"}`))
	if err != nil {
		panic(err)
	}
	o := v.(*jsonx.Object)
	if edit != nil {
		edit(o)
	}
	return jsonx.MarshalString(o)
}

func writeState(t *testing.T, root, dir, body string) {
	t.Helper()
	d := filepath.Join(root, ".alma", "presentations", dir)
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "presentation.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func setElements(els string) func(o *jsonx.Object) {
	return func(o *jsonx.Object) {
		v, err := jsonx.Parse([]byte(els))
		if err != nil {
			panic(err)
		}
		o.Val("slides").([]any)[0].(*jsonx.Object).Set("elements", v)
	}
}

func TestLocalModel(t *testing.T) {
	root := t.TempDir()
	resolved := filepath.Join(root, "deck.pptx")
	model := func(pid any) (string, bool) {
		t.Helper()
		p, ok := localModel(root, resolved, pid)
		if !ok {
			return "", false
		}
		return jsonx.MarshalString(p), true
	}
	if got, ok := model(nil); !ok || got != "null" {
		t.Fatalf("no state dir: %v %s", ok, got)
	}
	writeState(t, root, "a", deck("a", "deck.pptx", "2026-01-02T00:00:00Z", nil))
	writeState(t, root, "old", deck("old", "deck.pptx", "2025-01-02T00:00:00Z", nil))
	writeState(t, root, "other", deck("other", "x/other.pptx", "2027-01-02T00:00:00Z", func(o *jsonx.Object) { o.Set("version", 2.0) }))
	writeState(t, root, "notjson-other", `{"outputPath":"elsewhere.pptx","version":`) // can't parse: defer
	os.MkdirAll(filepath.Join(root, ".alma", "presentations", "empty"), 0o755)
	os.WriteFile(filepath.Join(root, ".alma", "presentations", "file"), nil, 0o644)

	if _, ok := model(nil); ok {
		t.Fatal("a file Go cannot parse must defer")
	}
	os.RemoveAll(filepath.Join(root, ".alma", "presentations", "notjson-other"))
	want := `{"id":"a","revision":2,"title":"T","layout":"wide","statePath":` + jsonx.MarshalString(filepath.Join(".alma", "presentations", "a", "presentation.json")) + `,"slides":[{"id":"s1","index":0,"elements":[{"id":"t1","type":"text","label":"hi","x":0,"y":0,"w":1,"h":1,"zIndex":0}]}]}`
	for _, pid := range []any{nil, "a", "old-missing", 7.0, "other"} {
		if got, ok := model(pid); !ok || got != want {
			t.Fatalf("pid %v: %v %s", pid, ok, got)
		}
	}
	// The fast path returns a matching state even when it is not the latest.
	if got, ok := model("old"); !ok || !strings.Contains(got, `"id":"old"`) {
		t.Fatalf("fast path: %v %s", ok, got)
	}
	if _, ok := model("a/../a"); ok {
		t.Fatal("a presentationId with a slash must defer")
	}
	if _, ok := model(`a\b`); ok == (runtime.GOOS == "windows") {
		t.Fatal("a presentationId with a backslash defers on Windows only")
	}
	// A matching state Go's schema rejects defers.
	writeState(t, root, "bad", deck("bad", "deck.pptx", "2026-01-02T00:00:00Z", func(o *jsonx.Object) { o.Set("version", 2.0) }))
	if _, ok := model(nil); ok {
		t.Fatal("invalid matching state must defer")
	}
	os.RemoveAll(filepath.Join(root, ".alma", "presentations", "bad"))
	// A full tie is broken by readdir order in Node: defer.
	writeState(t, root, "tie", deck("tie", "./deck.pptx", "2026-01-02T00:00:00.000Z", nil))
	if _, ok := model(nil); ok {
		t.Fatal("a tie must defer")
	}
	// More slides wins the tie.
	writeState(t, root, "tie", deck("tie", "./deck.pptx", "2026-01-02T00:00:00.000Z", func(o *jsonx.Object) {
		s := o.Val("slides").([]any)
		o.Set("slides", append(s, s[0]))
	}))
	if got, ok := model(nil); !ok || !strings.Contains(got, `"id":"tie"`) || !strings.Contains(got, `"index":1`) {
		t.Fatalf("slides tiebreak: %v %s", ok, got)
	}
	os.RemoveAll(filepath.Join(root, ".alma", "presentations", "tie"))
	os.RemoveAll(filepath.Join(root, ".alma", "presentations", "old"))

	set := func(els string) {
		t.Helper()
		writeState(t, root, "a", deck("a", "deck.pptx", "2026-01-02T00:00:00Z", setElements(els)))
	}
	// Chart points, labels, colours.
	set(`[{"type":"chart","id":"c","x":1,"y":2,"w":8,"h":4,"zIndex":3,"chartType":"bar","categories":["Q1","Q2"],
		"series":[{"name":"S","values":[2,-1.5],"color":"abcdef","pointColors":[null]}]},
		{"type":"table","id":"tb","x":0,"y":0,"w":1,"h":1,"rows":[[]]},
		{"type":"code","id":"cd","x":0,"y":0,"w":1,"h":1,"code":"x","language":""},
		{"type":"icon","id":"ic","x":0,"y":0,"w":1,"h":1,"name":"a-b","altText":"` + strings.Repeat("x", 90) + `"}]`)
	got, ok := model(nil)
	if !ok {
		t.Fatal("chart deck deferred")
	}
	for _, s := range []string{
		`{"id":"c","type":"chart","label":"bar chart","x":1,"y":2,"w":8,"h":4,"zIndex":3}`,
		`"id":"c::series-0::point-1","type":"chart-point","label":"S · Q2: -1.5"`,
		`"zIndex":3.5,"parentElementId":"c","chartPoint":{"chartElementId":"c","seriesIndex":0,"pointIndex":0,"seriesName":"S","category":"Q1","value":2,"seriesColor":"ABCDEF","pointColor":null}`,
		`"value":-1.5,"seriesColor":"ABCDEF"}`,
		`"label":"Table"`, `"label":"Code block"`, `"label":"` + strings.Repeat("x", 80) + `"`,
	} {
		if !strings.Contains(got, s) {
			t.Fatalf("missing %s in %s", s, got)
		}
	}
	// Defer: a label cut inside a surrogate pair, a missing point value,
	// a lone surrogate escape, a schema failure.
	for _, els := range []string{
		`[{"type":"image","id":"i","x":0,"y":0,"w":1,"h":1,"path":"p","altText":"` + strings.Repeat("x", 79) + `😀"}]`,
		`[{"type":"chart","id":"c","x":0,"y":0,"w":1,"h":1,"chartType":"column","categories":["a","b"],"series":[{"name":"S","values":[1]}]}]`,
		`[{"type":"text","id":"t","x":0,"y":0,"w":0,"h":1}]`,
		`[{"type":"nope","id":"t","x":0,"y":0,"w":1,"h":1}]`,
		`[{"type":"text","id":"t","x":0,"y":0,"w":1,"h":1,"zIndex":1.5}]`,
		`[{"type":"text","id":"t","x":0,"y":0,"w":1,"h":1,"color":"#ffffff"}]`,
		`[{"type":"text","id":"t","x":0,"y":0,"w":1,"h":1,"hyperlink":{"url":"u","slide":1}}]`,
		`[{"type":"text","id":"t","x":0,"y":0,"w":1,"h":1,"bullet":false}]`,
		`[{"type":"text","id":"t","x":0,"y":0,"w":1,"h":1,"fontSize":null}]`,
	} {
		set(els)
		if got, ok := model(nil); ok {
			t.Fatalf("%s: want defer, got %s", els, got)
		}
	}
	// A lone surrogate escape (written raw: jsonx would turn it into U+FFFD).
	set(`[{"type":"text","id":"t","x":0,"y":0,"w":1,"h":1,"text":"SURR"}]`)
	b, _ := os.ReadFile(filepath.Join(root, ".alma", "presentations", "a", "presentation.json"))
	writeState(t, root, "a", strings.Replace(string(b), "SURR", `\ud800`, 1))
	if _, ok := model(nil); ok {
		t.Fatal("lone surrogate escape: want defer")
	}
	// The cut is fine when it lands between whole characters.
	set(`[{"type":"image","id":"i","x":0,"y":0,"w":1,"h":1,"path":"p","altText":"` + strings.Repeat("x", 78) + `😀z"}]`)
	if got, ok := model(nil); !ok || !strings.Contains(got, `"label":"`+strings.Repeat("x", 78)+`😀"`) {
		t.Fatalf("surrogate-safe cut: %v %s", ok, got)
	}
	// Dates zod accepts but Go leaves to Node.
	for _, d := range []string{"2026-01-02T00:00Z", "2026-01-02T00:00:00.1234Z", "2026-02-30T00:00:00Z", "2026-01-02T00:00:00+01:00"} {
		writeState(t, root, "a", deck("a", "deck.pptx", d, nil))
		if _, ok := model(nil); ok {
			t.Fatalf("%s: want defer", d)
		}
	}
}

func TestSchemaEdges(t *testing.T) {
	for _, tc := range []struct {
		v    string
		want bool
	}{
		{`{"url":"u"}`, true}, {`{"slide":2}`, true}, {`{}`, false}, {`{"url":""}`, false}, {`{"slide":0}`, false}, {`{"slide":1.5}`, false},
	} {
		v, _ := jsonx.Parse([]byte(tc.v))
		if hyperlinkOK(v) != tc.want {
			t.Fatalf("hyperlink %s", tc.v)
		}
	}
	for _, tc := range []struct {
		v    any
		want bool
	}{
		{1.0, true}, {9007199254740991.0, true}, {9007199254740992.0, false}, {-1.0, false}, {0.5, false},
	} {
		if numOK(tc.v, 0, inf, false, true) != tc.want {
			t.Fatalf("int %v", tc.v)
		}
	}
	if s, ok := slice16("ab😀", 3); ok || s != "ab" {
		t.Fatalf("slice16 split: %q %v", s, ok)
	}
	if s, ok := slice16("ab😀", 4); !ok || s != "ab😀" {
		t.Fatalf("slice16 whole: %q %v", s, ok)
	}
}
