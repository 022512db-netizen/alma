//go:build e2e

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// TestE2EZ6TimeClear: clearing a segment of the memory sleep time reports
// "" (the element's input event with an empty value), which origin saves;
// the other segments keep their values.
func TestE2EZ6TimeClear(t *testing.T) {
	p := theme.Light()
	val := "03:00"
	var got []string
	id := new(int)
	delete(x2TimeStates, id)
	tt := x2Tester(func(c *ui.Context) {
		ui.Column(c).Padding(20, 20).Background(p.Background).Grow(1).Children(func() {
			if v, ok := x2TimeInput(c, p, id, 104, val); ok {
				val = v
				got = append(got, v)
			}
		})
	}, 420, 200, false)
	if err := tt.Click("x2-time-seg-0"); err != nil {
		t.Fatalf("hour segment: %v", err)
	}
	x2Settle(tt)
	tt.Key(0, ui.KeyBackspace)
	x2Settle(tt)
	if val != "" || len(got) != 1 {
		t.Fatalf("Backspace on the hour: %q (reports %q), want \"\"", val, got)
	}
	tt.Key(0, ui.KeyUp)
	x2Settle(tt)
	if len(val) != 5 || val[2:] != ":00" {
		t.Errorf("ArrowUp after clearing: %q, want the hour back with :00", val)
	}
}

// TestE2EZ6CaptureChecks: collectRedactionCandidates' per-element checks —
// text under three characters, a button's label, a single-line input and
// an empty textarea are no candidates; a textarea with text is; inside
// list markers sit in the li's box, outside ones do not; the sidebar
// offers only its marked p/h1.
func TestE2EZ6CaptureChecks(t *testing.T) {
	a := New()
	a.sb.fv.mainLeft = 200
	var ctx *ui.Context
	one, empty, filled := "single line value", "", "Some notes"
	inside := &markdown.Options{Theme: &markdown.Theme{InsideMarkers: true}}
	tt := x2Tester(func(c *ui.Context) {
		ctx = c
		ui.Row(c).Background(ui.Hex("#ffffff")).Grow(1).Children(func() {
			ui.Column(c).Width(200).Padding(60, 10).Gap(10).Children(func() {
				ui.Text(c, "Sidebar row title")
				ui.MarkBlock(ui.Text(c, "No chat history"), false)
			})
			ui.Column(c).Grow(1).Padding(60, 20).Gap(12).Children(func() {
				ui.Text(c, "ab").FontSize(20)
				ui.Text(c, "A paragraph of text.")
				ui.ButtonBase(c.Key("btn")).Size(120, 30).Children(func() { ui.Text(c, "Button label") })
				ui.TextInput(c.Key("in"), &one).Width(300)
				ui.TextArea(c.Key("ta1"), &empty).Label("Empty notes").Size(300, 60)
				ui.TextArea(c.Key("ta2"), &filled).Label("Filled notes").Size(300, 60)
				markdown.View(c, "- Inside item", inside)
				markdown.View(c, "- Outside item", &markdown.Options{})
			})
		})
	}, 900, 800, false)
	x2Settle(tt)
	cands := a.gwcCandidates(ctx, 900, 800)
	in := func(r ui.Rect) []ui.Rect {
		var out []ui.Rect
		for _, cd := range cands {
			if x2Inside(r, ui.Rect{X: cd.X, Y: cd.Y, W: cd.W, H: cd.H}) {
				out = append(out, ui.Rect{X: cd.X, Y: cd.Y, W: cd.W, H: cd.H})
			}
		}
		return out
	}
	want := map[string]bool{
		"ab": false, "A paragraph of text.": true, "Button label": false,
		"Sidebar row title": false, "No chat history": true,
		"Empty notes": false, "Filled notes": true, "Inside item": true, "Outside item": true,
	}
	find := func(s string) (ui.Rect, bool) {
		if r, ok := tt.Find(s); ok {
			return r, true
		}
		for _, x := range tt.Texts() { // an inside marker leads its item's text
			if strings.HasSuffix(x, s) {
				return tt.Find(x)
			}
		}
		return ui.Rect{}, false
	}
	for s, w := range want {
		r, ok := find(s)
		if !ok {
			t.Errorf("%q not found", s)
			continue
		}
		if got := len(in(r)) > 0; got != w {
			t.Errorf("%q: candidate %v, want %v (%v)", s, got, w, cands)
		}
	}
	for _, cd := range cands {
		if cd.W >= 299 && cd.W <= 301 && cd.H < 40 {
			t.Errorf("a single-line input is a candidate: %v", cd)
		}
	}
	if r, ok := find("Inside item"); ok {
		if o, ok := find("Outside item"); ok {
			// the inside li's box is the list's, from the bullet on; the
			// outside one starts after the list's marker column
			ci, co := in(r), in(o)
			if len(ci) != 1 || len(co) != 1 || ci[0].X >= co[0].X {
				t.Errorf("li boxes: inside %v, outside %v", ci, co)
			}
		}
	}
	if r, ok := find("Outside item"); ok {
		if c := in(r); len(c) == 1 && c[0].X < r.X-4 {
			t.Errorf("outside marker: li box %v holds the bullet (text %v)", c[0], r)
		}
	}
	shot(t, tt, "z6-capture-checks")
}

// TestE2EZ6CaptureApp lists the window-capture candidates of the whole
// app on home, after a reply and with a composer draft, for comparison
// with origin's collectRedactionCandidates (z6-out/cap/ref/*.json).
func TestE2EZ6CaptureApp(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	llm := fakeLLM(t)
	body, _ := json.Marshal(map[string]any{
		"id": "fake", "name": "Fake", "type": "custom", "apiKey": "x", "baseURL": llm,
		"enabled": true, "models": []string{"fake-1"}, "apiFormat": "openai-chat",
	})
	if resp, err := http.Post(base+"/api/providers", "application/json", bytes.NewReader(body)); err == nil {
		resp.Body.Close()
	}
	if err := api.NewClient(base).UpdateSettings(context.Background(), map[string]any{"chat": map[string]any{"defaultModel": "fake:fake-1"}}); err != nil {
		t.Fatal(err)
	}
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	var ctx *ui.Context
	tt := ui.NewTester(func(c *ui.Context) { ctx = c; a.View(c) }, 1280, 820)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "connect", 20*time.Second, tt, func() bool {
		return a.connected && a.threadsReady && len(a.models) > 0 && a.defaultModel != ""
	})
	tt.Advance(2 * time.Second)
	dump := func(name string) {
		tt.Frame()
		cands := a.gwcCandidates(ctx, 1280, 820)
		type row struct{ X, Y, W, H float32 }
		var rows []row
		for _, c := range cands {
			t.Logf("%s: %.1f %.1f %.1f %.1f", name, c.X, c.Y, c.W, c.H)
			rows = append(rows, row{c.X, c.Y, c.W, c.H})
		}
		if dir := os.Getenv("ALMA_E2E_SHOTS"); dir != "" {
			b, _ := json.Marshal(rows)
			_ = os.WriteFile(dir+"/z6-cap-"+name+".cands.json", b, 0o644)
		}
		shot(t, tt, "z6-cap-"+name)
	}
	dump("home")
	a.send("Say hi")
	p.until(t, "thread", 10*time.Second, tt, func() bool { return a.current != "" })
	id := a.current
	p.until(t, "reply", 30*time.Second, tt, func() bool {
		ts := a.states[id]
		if ts == nil || ts.data == nil || a.generating[id] {
			return false
		}
		for _, m := range ts.data.Messages {
			if m.Role() == "assistant" && strings.Contains(messageText(&m), "fmt.Println") {
				return true
			}
		}
		return false
	})
	tt.Advance(3 * time.Second)
	tt.Move(10, 400)
	tt.Advance(300 * time.Millisecond)
	dump("chat")
	tt.Type("draft note")
	tt.Advance(300 * time.Millisecond)
	dump("chat-draft")
}

// TestE2EZ6DeepSeekLogo: ProviderLogo's deepseek case is DeepSeekMono,
// not the Blocks fallback.
func TestE2EZ6DeepSeekLogo(t *testing.T) {
	id, ok := provTypeBrand["deepseek"]
	if !ok || id != "DeepSeek" {
		t.Fatalf("deepseek maps to %q", id)
	}
	if s := provBrand(id); s == nil || s == siProvBlocks {
		t.Fatal("no DeepSeek brand icon")
	}
}
