//go:build e2e

package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// x2Tester is a standalone tester over view, light or dark.
func x2Tester(view func(c *ui.Context), w, h int, dark bool) *ui.Tester {
	tt := ui.NewTester(view, w, h)
	tt.SetDark(dark)
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	return tt
}

func x2Settle(tt *ui.Tester) {
	for range 8 {
		tt.Advance(30 * time.Millisecond)
		tt.Frame()
	}
}

func x2Inside(r, o ui.Rect) bool {
	return r.X >= o.X-0.5 && r.Y >= o.Y-0.5 && r.X+r.W <= o.X+o.W+0.5 && r.Y+r.H <= o.Y+o.H+0.5
}

// TestE2EX2CodeTheme: the code colours follow the active base46 scheme
// (generateShikiTheme), and fall back to one-dark-pro without one.
func TestE2EX2CodeTheme(t *testing.T) {
	a := New()
	p := theme.Dark()
	d := a.tcStore()
	d.preview = nil
	a.x2ThemeSync(p)
	if got := x2CodePal(true)[artRKeyword]; got != ui.Hex(artCodeDark[artRKeyword]) {
		t.Errorf("no scheme: keyword %v, want one-dark-pro's", got)
	}
	gen := x2CodeGen(true)
	name := "gruvchad"
	b := tcThemes[name]
	if b == nil {
		t.Fatalf("no %s scheme", name)
	}
	d.preview = &name
	a.x2ThemeSync(p)
	if x2CodeGen(true) == gen {
		t.Errorf("the scheme change kept the generation")
	}
	pal := x2CodePal(true)
	for role, key := range map[artRole]string{artRKeyword: "base0E", artRString: "base0B", artRFunction: "base0D", artRType: "base0A", artRNumber: "base09"} {
		if pal[role] != ui.Hex(b.Base16[key]) {
			t.Errorf("role %d: %v, want %s %s", role, pal[role], key, b.Base16[key])
		}
	}
	d.preview = nil
	a.x2ThemeSync(p)
	if got := x2CodePal(true)[artRKeyword]; got != ui.Hex(artCodeDark[artRKeyword]) {
		t.Errorf("scheme cleared: keyword %v", got)
	}
}

// TestE2EX2TimeInput: the memory sleep time is Chromium's segmented
// time field: ArrowUp/Down step the focused segment, the indicator opens
// the picker, whose cells set the value.
func TestE2EX2TimeInput(t *testing.T) {
	for _, dark := range []bool{false, true} {
		p := theme.Light()
		if dark {
			p = theme.Dark()
		}
		val := "03:00"
		id := new(int)
		delete(x2TimeStates, id)
		tt := x2Tester(func(c *ui.Context) {
			ui.Column(c).Padding(20, 20).Background(p.Background).Grow(1).Children(func() {
				if v, ok := x2TimeInput(c, p, id, 104, val); ok {
					val = v
				}
			})
		}, 420, 320, dark)
		if err := tt.Click("x2-time-seg-0"); err != nil {
			t.Fatalf("hour segment: %v", err)
		}
		x2Settle(tt)
		tt.Key(0, ui.KeyUp)
		x2Settle(tt)
		if val != "04:00" {
			t.Errorf("ArrowUp on the hour: %q", val)
		}
		tt.Key(0, ui.KeyDown)
		tt.Key(0, ui.KeyDown)
		x2Settle(tt)
		if val != "02:00" {
			t.Errorf("ArrowDown twice: %q", val)
		}
		if err := tt.Click("x2-time-seg-1"); err != nil {
			t.Fatalf("minute segment: %v", err)
		}
		x2Settle(tt)
		tt.Key(0, ui.KeyUp)
		x2Settle(tt)
		if val != "02:01" {
			t.Errorf("ArrowUp on the minutes: %q", val)
		}
		if err := tt.Click("Show time picker"); err != nil {
			t.Fatalf("picker: %v", err)
		}
		x2Settle(tt)
		if _, ok := tt.Find("x2-time-pick-0-02"); !ok {
			t.Errorf("picker shows no hour cells")
		}
		shot(t, tt, fmt.Sprint("x2-time-picker-dark=", dark))
		if err := tt.Click("x2-time-pick-1-05"); err != nil {
			t.Errorf("minute cell: %v", err)
		}
		x2Settle(tt)
		if val != "02:05" {
			t.Errorf("picker cell: %q, want 02:05", val)
		}
	}
}

// TestE2EX2TextareaGrip: settings textareas carry the resizer; dragging
// it sets the height.
func TestE2EX2TextareaGrip(t *testing.T) {
	for _, dark := range []bool{false, true} {
		p := theme.Light()
		if dark {
			p = theme.Dark()
		}
		a, b := "Summary line", "One\nTwo"
		tt := x2Tester(func(c *ui.Context) {
			ui.Column(c).Padding(20, 20).Gap(20).Background(p.Background).Grow(1).Children(func() {
				g5Textarea(c.Key("g5"), p, &a, "Placeholder", 52)
				g3Textarea(c.Key("g3"), p, &b, "Placeholder", 0)
			})
		}, 480, 520, dark)
		grips := tt.FindAll("Resize")
		if len(grips) != 2 {
			t.Fatalf("grips: %d, want 2", len(grips))
		}
		r := grips[0]
		x, y := r.X+r.W/2, r.Y+r.H/2
		tt.Press(x, y)
		for i := 1; i <= 6; i++ {
			tt.Move(x, y+float32(i)*10)
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
		tt.Release(x, y+60)
		x2Settle(tt)
		after := tt.FindAll("Resize")
		if len(after) != 2 {
			t.Fatalf("grips after the drag: %d", len(after))
		}
		if d := after[0].Y - r.Y; d < 54 || d > 66 {
			t.Errorf("the drag moved the bottom by %.1f, want 60", d)
		}
		if d := after[1].Y - grips[1].Y; d < 54 || d > 66 {
			t.Errorf("the next textarea moved by %.1f, want 60", d)
		}
		shot(t, tt, fmt.Sprint("x2-textarea-grip-dark=", dark))
	}
}

// TestE2EX2NumberStep: ArrowUp/Down in a number field step its value and
// put the caret at the end, as Chromium's type=number does.
func TestE2EX2NumberStep(t *testing.T) {
	p := theme.Light()
	var d g3NumDraft
	val := 2048.0
	tt := x2Tester(func(c *ui.Context) {
		ui.Column(c).Padding(20, 20).Background(p.Background).Grow(1).Children(func() {
			if v, ok := g3NumberInputStyled(c.Key("n"), p, &d, val, 1, 8192, true, false, func(e ui.Element) { e.Width(160) }); ok {
				val = v
			}
		})
	}, 360, 200, false)
	tt.ClickAt(34, 36) // early in "2048"
	x2Settle(tt)
	before, ok := tt.TextCaret()
	if !ok {
		t.Fatalf("no caret after the click")
	}
	tt.Key(0, ui.KeyUp)
	x2Settle(tt)
	if val != 2049 {
		t.Errorf("ArrowUp: %v, want 2049", val)
	}
	after, _ := tt.TextCaret()
	if after.X <= before.X+4 {
		t.Errorf("caret stayed at %.1f (was %.1f); want the end", after.X, before.X)
	}
	tt.ClickAt(34, 36)
	x2Settle(tt)
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyDown)
	x2Settle(tt)
	if val != 2047 {
		t.Errorf("ArrowDown twice: %v, want 2047", val)
	}
	end, _ := tt.TextCaret()
	if end.X <= before.X+4 {
		t.Errorf("caret after ArrowDown at %.1f; want the end", end.X)
	}
	shot(t, tt, "x2-number-step")
}

// TestE2EX2EmbedOrder: equal scores keep the order cmdk's earlier sorts
// of the same popover session left in the DOM; a new session starts over.
func TestE2EX2EmbedOrder(t *testing.T) {
	e := &memEmbed{}
	x2EmbedReset(e)
	defer x2EmbedReset(e)
	g := []string{"Local"}
	run := func(search string, keys []string, scores []float64) []string {
		gord, iord := x2EmbedOrder(e, search, g, [][]string{keys}, [][]float64{scores})
		if len(gord) != 1 {
			t.Fatalf("groups: %v", gord)
		}
		var out []string
		for _, i := range iord[0] {
			out = append(out, keys[i])
		}
		return out
	}
	all := []string{"a", "b", "c"}
	if got := run("x", all, []float64{0.5, 1, 1}); !slices.Equal(got, []string{"b", "c", "a"}) {
		t.Errorf("scored: %v", got)
	}
	if got := run("y", all, []float64{1, 1, 1}); !slices.Equal(got, []string{"b", "c", "a"}) {
		t.Errorf("equal scores after a sort: %v, want the DOM's b c a", got)
	}
	if got := run("", all, []float64{1, 1, 1}); !slices.Equal(got, []string{"b", "c", "a"}) {
		t.Errorf("no search: %v, want no sort", got)
	}
	// b unmounts; back, React puts it before its next mounted sibling (c).
	if got := run("z", []string{"a", "c"}, []float64{1, 1}); !slices.Equal(got, []string{"c", "a"}) {
		t.Errorf("b filtered out: %v", got)
	}
	if got := run("y", all, []float64{1, 1, 1}); !slices.Equal(got, []string{"b", "c", "a"}) {
		t.Errorf("b back: %v, want b c a", got)
	}
	x2EmbedReset(e)
	if got := run("y", all, []float64{1, 1, 1}); !slices.Equal(got, all) {
		t.Errorf("new session: %v", got)
	}
	// Groups: visible ones sorted by best score from registration order.
	x2EmbedReset(e)
	gord, _ := x2EmbedOrder(e, "q", []string{"G1", "G2", "G3"}, [][]string{{"a"}, {"b"}, {"c"}}, [][]float64{{0.2}, {0.9}, {0.9}})
	if !slices.Equal(gord, []int{1, 2, 0}) {
		t.Errorf("groups: %v", gord)
	}
}

// TestE2EX2CaptureBlocks: window-capture redaction suggests a quote, a
// code block, a list item and a table cell whole, and no header cell.
func TestE2EX2CaptureBlocks(t *testing.T) {
	a := New()
	a.sb.fv.mainLeft = 0
	var code strings.Builder
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&code, "line %d of the code\n", i)
	}
	src := "# Heading\n\nA paragraph of text.\n\n> Quoted line one.\n>\n> Quoted line two.\n\n" +
		"```\n" + code.String() + "```\n\n- Item one\n- Item two\n\n| Head A | Head B |\n| --- | --- |\n| Cell 1 | Cell 2 |\n| Cell 3 | Cell 4 |\n"
	var ctx *ui.Context
	md := &markdown.Options{}
	tt := x2Tester(func(c *ui.Context) {
		ctx = c
		ui.Column(c).Padding(60, 20).Background(ui.Hex("#ffffff")).Grow(1).Children(func() {
			markdown.View(c, src, md)
		})
	}, 900, 1400, false)
	x2Settle(tt)
	cands := a.gwcCandidates(ctx, 900, 1400)
	in := func(r ui.Rect) []ui.Rect {
		var out []ui.Rect
		for _, cd := range cands {
			if x2Inside(r, ui.Rect{X: cd.X, Y: cd.Y, W: cd.W, H: cd.H}) {
				out = append(out, ui.Rect{X: cd.X, Y: cd.Y, W: cd.W, H: cd.H})
			}
		}
		return out
	}
	q1, ok1 := tt.Find("Quoted line one.")
	q2, ok2 := tt.Find("Quoted line two.")
	if !ok1 || !ok2 {
		t.Fatalf("quote paragraphs not found")
	}
	if c1, c2 := in(q1), in(q2); len(c1) != 1 || len(c2) != 1 || c1[0] != c2[0] {
		t.Errorf("quote: %v / %v, want one block holding both paragraphs", c1, c2)
	}
	tall := 0
	for _, cd := range cands {
		if cd.H > 40*10 {
			tall++
		}
	}
	if tall != 1 {
		t.Errorf("code block: %d candidates taller than its 40 lines, want 1", tall)
	}
	if r, ok := tt.Find("Head A"); ok && len(in(r)) != 0 {
		t.Errorf("a header cell is a candidate")
	}
	if r, ok := tt.Find("Cell 1"); !ok {
		t.Errorf("no cell")
	} else if c := in(r); len(c) != 1 || c[0].W <= r.W+4 {
		t.Errorf("cell: %v for text %v, want the td box", c, r)
	}
	if r, ok := tt.Find("Item one"); !ok {
		t.Errorf("no list item")
	} else if c := in(r); len(c) != 1 || c[0].X < r.X-4 { // z6: an outside marker is outside the li's box
		t.Errorf("list item: %v for text %v, want the li box without its outside marker", c, r)
	}
	for _, s := range []string{"Heading", "A paragraph of text."} {
		if r, ok := tt.Find(s); !ok || len(in(r)) != 1 {
			t.Errorf("%q is not one candidate", s)
		}
	}
	shot(t, tt, "x2-capture-blocks")
}

// TestE2EX2HbServerProbe: with no capture, the Accessibility modal opens
// only when the server's own probe would come back empty (no pid to
// traverse, no URL) and AX is denied, not on Alma's AX trust alone.
func TestE2EX2HbServerProbe(t *testing.T) {
	if !hbSupported {
		t.Skip("macOS only")
	}
	defer hbReset()
	saveFront, saveTrav, saveAX, saveAuto := hbFrontFn, hbTraverseFn, hbAXGranted, hbAutoModal
	defer func() { hbFrontFn, hbTraverseFn, hbAXGranted, hbAutoModal = saveFront, saveTrav, saveAX, saveAuto }()
	hbAutoModal = true
	hbAXGranted = func() bool { return false }
	p := &pump{ch: make(chan func(), 64)}
	a := New()
	a.post = p.post
	a.qw.quick = true
	pid := 7
	var front *hbFrontApp
	hbFrontFn = func(int) *hbFrontApp { return front }
	hbTraverseFn = func(pid int, _, _ string) *hbTraversal { return hbEmptyTraversal(pid) }
	wait := func() bool {
		for range 100 {
			hbQc.mu.Lock()
			n := hbQc.needsAx
			hbQc.mu.Unlock()
			if n {
				return true
			}
			time.Sleep(10 * time.Millisecond)
		}
		return false
	}
	// A pid: the traversal comes back ('partial'), no modal.
	hbReset()
	hbQc.pollActive = true
	front = &hbFrontApp{Pid: &pid, PermissionDenied: true}
	a.hbPayload("generate_response", map[string]any{})
	if wait() {
		t.Errorf("modal with a probed pid")
	}
	// Nothing at all and AX denied: the modal.
	hbReset()
	hbQc.pollActive = true
	front = &hbFrontApp{PermissionDenied: true}
	a.hbPayload("generate_response", map[string]any{})
	if !wait() {
		t.Errorf("no modal for an empty probe without AX")
	}
	// A browser URL counts as captured.
	hbReset()
	hbQc.pollActive = true
	u := "https://example.com"
	front = &hbFrontApp{URL: &u, PermissionDenied: true}
	a.hbPayload("generate_response", map[string]any{})
	if wait() {
		t.Errorf("modal with a browser URL")
	}
}
