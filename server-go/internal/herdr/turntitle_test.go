package herdr

import (
	"os"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/herdrtranscript"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

func ttItems(v any) []*herdrtranscript.Item {
	out := []*herdrtranscript.Item{}
	for _, iv := range asAnyList(v) {
		o := objOf(iv)
		text, _ := o.Val("text").(string)
		out = append(out, &herdrtranscript.Item{ID: jsonx.ToString(o.Val("id")), Kind: jsonx.ToString(o.Val("kind")), Text: text})
	}
	return out
}

// ttReader is the golden's fake transcript: pages of items, reads recorded.
type ttReader struct {
	items []*herdrtranscript.Item
	stall bool
	reads []any
}

func (r *ttReader) ReadBefore(end int64, want int) (*herdrtranscript.Page, error) {
	r.reads = append(r.reads, []any{float64(end), float64(want)})
	if r.stall && end >= 0 {
		return &herdrtranscript.Page{Items: nil, Start: end, End: end}, nil
	}
	e := int64(len(r.items))
	if end >= 0 {
		e = end
	}
	s := e - int64(want)
	if s < 0 {
		s = 0
	}
	return &herdrtranscript.Page{Items: r.items[s:e], Start: s, End: e}, nil
}

func ttNull(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func runTurnTitleCase(t *testing.T, c *jsonx.Object) any {
	str := func(k string) string { s, _ := c.Val(k).(string); return s }
	switch c.Val("fn") {
	case "note":
		return IsAlmaNote(str("text"))
	case "latest":
		return LatestTurnOf(ttItems(c.Val("items"))).JS()
	case "read":
		r := &ttReader{items: ttItems(c.Val("items")), stall: jsonx.Truthy(c.Val("stall")), reads: []any{}}
		var turn *LatestTurn
		var err error
		if c.Has("first") {
			turn, err = ReadLatestTurnPages(r, int(jsonx.ToNumber(c.Val("first"))), int(jsonx.ToNumber(c.Val("step"))), int(jsonx.ToNumber(c.Val("max"))))
		} else {
			turn, err = ReadLatestTurn(r)
		}
		if err != nil {
			t.Fatal(err)
		}
		return obj("turn", turn.JS(), "reads", r.reads)
	case "ask":
		return ttNull(AskTitle(str("asked")))
	case "clean":
		return ttNull(CleanTitle(str("raw")))
	case "grounded":
		return ttNull(Grounded(str("title"), str("turn")))
	case "name":
		return ttNull(Grounded(CleanTitle(str("raw")), str("turn")))
	}
	t.Fatalf("unknown fn %v", c.Val("fn"))
	return nil
}

// TestTurnTitleGolden: turn-title.ts (isAlmaNote, latestTurn,
// readLatestTurn, askTitle, cleanTitle, grounded) and its Go port name the
// same turns the same way, for every case in testdata/turntitle-cases.json
// (turntitle.golden.test.ts writes the golden).
func TestTurnTitleGolden(t *testing.T) {
	raw, err := os.ReadFile("testdata/turntitle-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonx.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	cases := asList(ccGet(doc, "cases"))
	goldenRaw, err := os.ReadFile("testdata/turntitle-golden.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	golden := strings.Split(strings.TrimSuffix(string(goldenRaw), "\n"), "\n")
	if len(golden) != len(cases) {
		t.Fatalf("golden has %d lines, cases %d", len(golden), len(cases))
	}
	for i, cv := range cases {
		c := objOf(cv)
		got := jsonx.MarshalString(obj("name", c.Val("name"), "out", runTurnTitleCase(t, c)))
		if got != golden[i] {
			t.Errorf("case %d %v:\n go: %s\n ts: %s", i, c.Val("name"), got, golden[i])
		}
	}
}

// TestTurnTitleMirrorsNode: the lines of turn-title.ts and title-quotes.ts
// this port follows are still there (a change to them is a change to port).
func TestTurnTitleMirrorsNode(t *testing.T) {
	src := readNodeSource(t, "turn-title.ts")
	for _, want := range []string{
		"export const TURN_TITLE_TIMEOUT_MS = 6_000;",
		"const USER_CHARS = 1_200;",
		"const REPLY_CHARS = 800;",
		"return t.startsWith('<lead-report>') || /^Lead mode is (on|off) for this conversation\\b/.test(t);",
		"const text = [`User: ${clip(asked, USER_CHARS)}`, reply ? `Agent: ${clip(reply, REPLY_CHARS)}` : ''].filter(Boolean).join('\\n\\n');",
		"const LATEST_TURN_FIRST_WANT = 60;",
		"const LATEST_TURN_STEP_WANT = 256;",
		"const LATEST_TURN_MAX_PAGES = 16;",
		"for (let extra = pageNo + 1; first === 0 && curStart > 0 && extra < maxPages; extra++) {",
		"if (page.start === 0 || (end >= 0 && page.start >= end)) break;",
		"const ASK_TITLE_CHARS = 40;",
		".map(l => l.replace(/[*_`#>]+/g, ' ').replace(/\\s+/g, ' ').trim())",
		".find(l => l && !/^\\/\\S*$/.test(l));",
		".replace(/<\\/?[a-z][^>]*>/gi, ' ')",
		".replace(/^(title|标题)\\s*[:：]\\s*/i, '')",
		".replace(/^[*#\\s]+|[*\\s.。]+$/g, '')",
		"if (!u || u.length > 80) return null;",
		"const cjk = title.match(/[\\p{Script=Han}\\p{Script=Hiragana}\\p{Script=Katakana}\\p{Script=Hangul}]+/gu) ?? [];",
		"const words = (title.toLowerCase().match(/[a-z0-9]{4,}/g) ?? []).map(w => w.slice(0, 4));",
		"return s.length > n ? `${s.slice(0, n)}…` : s;",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("turn-title.ts no longer has %q", want)
		}
	}
	quotes, err := os.ReadFile("../../../electron/title-quotes.ts")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"const pairs: Record<string, string> = { '\"': '\"', \"'\": \"'\", '“': '”', '‘': '’', '「': '」', '`': '`' };",
		"if (!inner.includes(open) && !inner.includes(close)) {",
	} {
		if !strings.Contains(string(quotes), want) {
			t.Errorf("title-quotes.ts no longer has %q", want)
		}
	}
}
