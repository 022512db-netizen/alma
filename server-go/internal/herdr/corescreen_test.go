package herdr

import (
	"os"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestCoreScreenGolden runs testdata/corescreen-cases.json step by step and
// compares each line to testdata/corescreen-golden.jsonl, which
// electron/herdr/corescreen.golden.test.ts writes from core-screen.ts
// (HERDR_GOLDEN_UPDATE=1).
func TestCoreScreenGolden(t *testing.T) {
	raw, err := os.ReadFile("testdata/corescreen-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonx.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	cases := asList(ccGet(doc, "cases"))
	goldenRaw, err := os.ReadFile("testdata/corescreen-golden.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	golden := strings.Split(strings.TrimSuffix(string(goldenRaw), "\n"), "\n")
	if len(golden) != len(cases) {
		t.Fatalf("golden has %d lines, cases %d", len(golden), len(cases))
	}
	for i, c := range cases {
		line := jsonx.NewObject()
		line.Set("name", ccGet(c, "name"))
		line.Set("out", csRun(t, c))
		if got := jsonx.MarshalString(line); got != golden[i] {
			t.Errorf("case %d:\n go: %s\n ts: %s", i, got, golden[i])
		}
	}
}

func csRender(data string, cols, rows, height int) any {
	s, err := RenderRepaintScreen(data, cols, rows, height)
	if err != nil {
		o := jsonx.NewObject()
		o.Set("error", true)
		return o
	}
	return s.JSON()
}

func csRun(t *testing.T, c any) []any {
	out := []any{}
	for _, step := range asList(ccGet(c, "steps")) {
		kind := ccKeys(step)[0]
		v := ccGet(step, kind)
		switch kind {
		case "screen":
			data := ccGet(v, "data")
			text := ccStr(data)
			if l, ok := data.([]any); ok {
				var b strings.Builder
				for _, x := range l {
					b.WriteString(ccStr(x))
				}
				text = b.String()
			}
			out = append(out, csRender(text, int(ccNum(ccGet(v, "cols"))), int(ccNum(ccGet(v, "rows"))), int(ccNum(ccGet(v, "height")))))
		case "fixture":
			raw, err := os.ReadFile("../../../electron/herdr/__fixtures__/" + ccStr(ccGet(v, "file")))
			if err != nil {
				t.Fatal(err)
			}
			f, err := jsonx.Parse(raw)
			if err != nil {
				t.Fatal(err)
			}
			cols, rows := int(ccNum(ccGet(f, "cols"))), int(ccNum(ccGet(f, "rows")))
			if h, _ := ccGet(v, "history").(bool); h {
				out = append(out, csRender(ccStr(ccGet(f, "repaint")), cols, 0, rows))
			} else {
				out = append(out, csRender(ccStr(ccGet(f, "repaint")), cols, rows, 0))
			}
		case "width":
			ws := []any{}
			for _, cp := range asList(v) {
				ws = append(ws, float64(ScreenCellWidth(rune(ccNum(cp)))))
			}
			out = append(out, ws)
		case "widths":
			ranges := []any{}
			var last []any
			for cp := rune(0); cp <= 0x10ffff; cp++ {
				w := ScreenCellWidth(cp)
				if w == 1 {
					continue
				}
				if last != nil && last[1] == float64(cp-1) && last[2] == float64(w) {
					last[1] = float64(cp)
					continue
				}
				last = []any{float64(cp), float64(cp), float64(w)}
				ranges = append(ranges, last)
			}
			out = append(out, ranges)
		default:
			t.Fatalf("unknown step %s", kind)
		}
	}
	return out
}

// A redraw that sends the cursor above the screen and then draws there is
// an error, not a crash.
func TestCoreScreenThrow(t *testing.T) {
	if _, err := RenderRepaintScreen("\x1b7a\r\nb\r\nc\x1b8\x1b[?1049hx", 10, 0, 2); err != ErrRepaint {
		t.Fatalf("err = %v", err)
	}
	if text, err := RenderRepaint("\x1b[31mhi", 10, 0, 0); err != nil || text != "\x1b[0;31mhi\x1b[0m" {
		t.Fatalf("%q %v", text, err)
	}
}
