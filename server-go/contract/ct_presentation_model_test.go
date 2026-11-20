//go:build contract

package contract

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// pmDeck is a presentation.json with the given top-level overrides (raw
// JSON members, appended so they win as duplicate keys) and slides.
func pmDeck(id, out, updated, slides string, extra ...string) string {
	s := `{"version":1,"revision":4,"id":"` + id + `","title":"Déck ` + id + `","outputPath":"` + out + `","assetBasePath":".",` +
		`"theme":{"name":"t","accent":"ff0000"},"story":{"audience":"a","purpose":"p","coreMessage":"m","narrative":["x","y"]},` +
		`"design":{"visualDirection":"v","imageDirection":"i","density":"dense"},` +
		`"slides":` + slides + `,"createdAt":"2026-01-01T00:00:00.000Z","updatedAt":"` + updated + `"`
	for _, e := range extra {
		s += "," + e
	}
	return s + "}"
}

func pmSlide(id, elements string) string {
	return `{"id":"` + id + `","layoutKey":"k","elements":` + elements + `}`
}

const pmText = `{"type":"text","id":"t1","x":1,"y":1,"w":4,"h":1,"text":"  hello  "}`

// pmRich covers every element type, defaults, and both chart geometries.
var pmRich = "[" + strings.Join([]string{
	pmSlide("s1", `[`+
		`{"type":"text","id":"t1","x":0.37,"y":1.25,"w":7.13,"h":1.1,"zIndex":4,"text":"\u00a0\u3000\ufeff  Ünïcode title — `+strings.Repeat("ab", 50)+`\n"},`+
		`{"type":"text","id":"t2","x":0,"y":0,"w":1,"h":1,"runs":[{"text":" run one ","color":"aabbcc","bullet":true},{"text":"two","hyperlink":{"url":"https://example.invalid"},"bullet":{"type":"number","characterCode":"25cf"}}],"animations":[{"effect":"fade","phase":"exit","spokes":2}]},`+
		`{"type":"text","id":"t3","x":0,"y":0,"w":1,"h":1,"runs":[{"text":""}]},`+
		`{"type":"image","id":"i1","x":0,"y":0,"w":1,"h":1,"path":"a.png","altText":"`+strings.Repeat("x", 78)+`😀tail","fit":"contain"},`+
		`{"type":"shape","id":"sh","x":0,"y":0,"w":1,"h":1,"shape":"roundRect","fill":"00ff00","rotation":-45,"hyperlink":{"slide":2,"tooltip":"go"}},`+
		`{"type":"svg","id":"sv","x":0,"y":0,"w":1,"h":1,"svg":"<svg/>","altText":"An svg"},`+
		`{"type":"diagram","id":"dg","x":0,"y":0,"w":1,"h":1,"source":"graph TD; A-->B","altText":"Flow","accent":"123abc","transparent":false},`+
		`{"type":"icon","id":"ic","x":0,"y":0,"w":1,"h":1,"name":"arrow-right","altText":"Arrow","strokeWidth":1.5},`+
		`{"type":"math","id":"mt","x":0,"y":0,"w":1,"h":1,"latex":"e^{i\\pi}","altText":"Euler"},`+
		`{"type":"qr","id":"qr","x":0,"y":0,"w":1,"h":1,"data":"x","altText":"QR","margin":0},`+
		`{"type":"code","id":"cd","x":0,"y":0,"w":1,"h":1,"code":"print(1)"},`+
		`{"type":"code","id":"cd2","x":0,"y":0,"w":1,"h":1,"code":"x","language":"go"},`+
		`{"type":"table","id":"tb","x":0,"y":0,"w":1,"h":1,"rows":[["Name","Value","`+strings.Repeat("long ", 20)+`"],["a","b","c"]],"highlightRows":[1],"columnWidths":[1,2.5,3]},`+
		`{"type":"table","id":"tb2","x":0,"y":0,"w":1,"h":1,"rows":[[]]}`+
		`]`),
	pmSlide("s2", `[`+
		`{"type":"chart","id":"col","x":0.37,"y":1.13,"w":7.77,"h":4.31,"zIndex":2,"chartType":"column","categories":["Q1","Q2","Q3"],`+
		`"series":[{"name":"Rev","values":[12.5,-3.25,1e3],"color":"abcdef","pointColors":["ff00aa",null]},{"name":"Cost","values":[0.1,0.2,0.3,9]},{"name":"Net","values":[-7,3.3333333,0]}]},`+
		`{"type":"chart","id":"bar","x":1.01,"y":0.99,"w":6.6,"h":3.3,"chartType":"bar","title":"Bars","valueAxisMin":-10,"valueAxisMax":40,"categories":["a","b"],`+
		`"series":[{"name":"S","values":[33.3,-12]}]},`+
		`{"type":"chart","id":"zero","x":0,"y":0,"w":2,"h":2,"chartType":"column","categories":["z"],"series":[{"name":"Z","values":[0]}]},`+
		`{"type":"chart","id":"neg","x":0,"y":0,"w":2,"h":2,"chartType":"bar","categories":["n","m"],"series":[{"name":"N","values":[-5,-0.5]}]},`+
		`{"type":"chart","id":"line","x":0,"y":0,"w":2,"h":2,"chartType":"line","categories":["l"],"series":[{"name":"L","values":[1]}]},`+
		`{"type":"chart","id":"pie","x":0,"y":0,"w":2,"h":2,"chartType":"pie","title":"","categories":["p"],"series":[{"name":"P","values":[1]}]}`+
		`]`),
	`{"id":"s3","role":"hero","layoutKey":"k","background":"fafafa","backgroundGradient":{"stops":[{"position":0,"color":"000000"},{"position":1,"color":"ffffff","transparency":50}]},` +
		`"transition":{"type":"push","speed":"fast"},"speakerNotes":"n","elements":[` + pmText + `]}`,
}, ",") + "]"

// TestCtPresentationModelGolden: POST /api/presentations/model's answer,
// byte for byte, across state selection, every element type and the cases
// Go hands to Node.
func TestCtPresentationModelGolden(t *testing.T) {
	c := newClient(t)
	one := "[" + pmSlide("s1", "["+pmText+"]") + "]"
	two := "[" + pmSlide("s1", "["+pmText+"]") + "," + pmSlide("s2", "["+pmText+"]") + "]"
	type state struct{ dir, body string }
	cases := []struct {
		name   string
		states []state
		body   map[string]any // filePath defaults to deck.pptx
	}{
		{"empty", nil, nil},
		{"rich", []state{{"rich", pmDeck("rich", "deck.pptx", "2026-01-02T00:00:00.000Z", pmRich, `"layout":"standard"`, `"revision":0`)}}, nil},
		{"no revision or layout", []state{{"r", strings.Replace(pmDeck("r", "deck.pptx", "2026-01-02T00:00:00Z", one), `"revision":4,`, "", 1)}}, nil},
		{"pick latest", []state{
			{"old", pmDeck("old", "deck.pptx", "2025-01-02T00:00:00.000Z", one)},
			{"new", pmDeck("new", "./sub/../deck.pptx", "2026-03-02T10:00:00.5Z", one)},
			{"newrev", pmDeck("newrev", "deck.pptx", "2026-03-02T10:00:00.500Z", one, `"revision":5`)},
			{"newslides", pmDeck("newslides", "deck.pptx", "2026-03-02T10:00:00.500Z", two, `"revision":5`)},
			{"other", pmDeck("other", "other.pptx", "2027-01-02T00:00:00.000Z", one)},
			{"badother", pmDeck("badother", "other.pptx", "2027-01-02T00:00:00.000Z", one, `"version":2`)},
		}, nil},
		{"invalid newest", []state{
			{"new", pmDeck("new", "deck.pptx", "2026-01-02T00:00:00.000Z", one)},
			{"badmatch", pmDeck("badmatch", "deck.pptx", "2027-01-02T00:00:00.000Z", one, `"version":2`)},
		}, nil},
		{"fast path", []state{
			{"old", pmDeck("old", "deck.pptx", "2025-01-02T00:00:00.000Z", one)},
			{"new", pmDeck("new", "deck.pptx", "2026-01-02T00:00:00.000Z", one)},
		}, map[string]any{"presentationId": "old"}},
		{"stale id", []state{
			{"new", pmDeck("new", "deck.pptx", "2026-01-02T00:00:00.000Z", one)},
			{"other", pmDeck("other", "other.pptx", "2026-01-02T00:00:00.000Z", one)},
		}, map[string]any{"presentationId": "other"}},
		{"numeric id", []state{{"new", pmDeck("new", "deck.pptx", "2026-01-02T00:00:00.000Z", one)}}, map[string]any{"presentationId": 7}},
		{"unparseable neighbour", []state{
			{"new", pmDeck("new", "deck.pptx", "2026-01-02T00:00:00.000Z", one)},
			{"broken", `{"outputPath":"deck.pptx",`},
		}, nil},
		{"only invalid", []state{{"bad", pmDeck("bad", "deck.pptx", "2026-01-02T00:00:00.000Z", "[]", `"title":""`)}}, nil},
		{"minute precision date", []state{{"m", pmDeck("m", "deck.pptx", "2026-01-02T00:00Z", one)}}, nil},
		{"label cut in a pair", []state{{"cut", pmDeck("cut", "deck.pptx", "2026-01-02T00:00:00.000Z",
			"["+pmSlide("s", `[{"type":"svg","id":"v","x":0,"y":0,"w":1,"h":1,"svg":"<svg/>","altText":"`+strings.Repeat("x", 79)+`😀"}]`)+"]")}}, nil},
		{"missing point value", []state{{"mv", pmDeck("mv", "deck.pptx", "2026-01-02T00:00:00.000Z",
			"["+pmSlide("s", `[{"type":"chart","id":"c","x":0,"y":0,"w":1,"h":1,"chartType":"column","categories":["a","b"],"series":[{"name":"S","values":[1]}]}]`)+"]")}}, nil},
		{"overflowing chart", []state{{"big", pmDeck("big", "deck.pptx", "2026-01-02T00:00:00.000Z",
			"["+pmSlide("s", `[{"type":"chart","id":"big","x":0,"y":0,"w":2,"h":2,"chartType":"column","categories":["b","c"],"series":[{"name":"B","values":[1e308,-1e308]}]}]`)+"]")}}, nil},
		{"external path", []state{{"ext", pmDeck("ext", "ROOT/deck.pptx", "2026-01-02T00:00:00.000Z", one)}}, map[string]any{"isExternal": true, "filePath": "ROOT/deck.pptx"}},
	}
	var lines []string
	for _, tc := range cases {
		root := mcTempRoot(t)
		ws := mcWorkspace(t, c, root)
		wsRoot := str(ws["path"])
		if wsRoot == "" {
			wsRoot = root
		}
		for _, s := range tc.states {
			dir := filepath.Join(wsRoot, ".alma", "presentations", s.dir)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			body := strings.ReplaceAll(s.body, "ROOT", wsRoot)
			if err := os.WriteFile(filepath.Join(dir, "presentation.json"), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		body := map[string]any{"workspaceId": str(ws["id"]), "filePath": "deck.pptx"}
		for k, v := range tc.body {
			if s, ok := v.(string); ok {
				v = strings.ReplaceAll(s, "ROOT", wsRoot)
			}
			body[k] = v
		}
		r := c.post("/api/presentations/model", body)
		lines = append(lines, tc.name+": "+itoa(r.Status)+" "+strings.ReplaceAll(string(r.Body), wsRoot, "<root>"))
	}
	goldenCompare(t, "presentation-model.golden.txt", lines)
}
