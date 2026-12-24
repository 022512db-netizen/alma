package app

import (
	"bytes"
	"context"
	"image"
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The light goes round with no jump: the end of one pass is the start of
// the next, each step of the clock moves every dot only a little, and the
// band is always somewhere in the matrix or just leaving it.
func TestHdsWorkingLevels(t *testing.T) {
	first, last := hdsWorkingLevels(0), hdsWorkingLevels(.99999)
	for i := range first {
		if math.Abs(float64(first[i]-last[i])) > 1e-3 {
			t.Fatalf("dot %d jumps at the wrap: %.3f → %.3f", i, last[i], first[i])
		}
	}
	const steps = 40 // a 1.6s pass on the 25 fps clock
	prev := hdsWorkingLevels(0)
	for s := 1; s <= steps; s++ {
		lv := hdsWorkingLevels(float32(s) / steps)
		var top float32
		for i, v := range lv {
			if d := math.Abs(float64(v - prev[i])); d > .45 {
				t.Errorf("step %d: dot %d moves %.2f in one tick", s, i, d)
			}
			top = max(top, v)
		}
		if top < .2 {
			t.Errorf("step %d: the matrix is dark (brightest %.2f)", s, top)
		}
		prev = lv
	}
	// Top-left lights before bottom-right.
	lv := hdsWorkingLevels(1.0 / 7)
	if lv[0] <= lv[8] {
		t.Errorf("at the start of a pass the top-left dot (%.2f) should outshine the bottom-right (%.2f)", lv[0], lv[8])
	}
}

func hdsCropRGBA(img *image.RGBA, r ui.Rect, scale float32) []byte {
	x0 := max(0, int(r.X*scale))
	y0 := max(0, int(r.Y*scale))
	x1 := min(img.Bounds().Dx(), int((r.X+r.W)*scale))
	y1 := min(img.Bounds().Dy(), int((r.Y+r.H)*scale))
	var out []byte
	for y := y0; y < y1; y++ {
		off := y*img.Stride + x0*4
		out = append(out, img.Pix[off:off+(x1-x0)*4]...)
	}
	return out
}

// TestHdsWorkingDisplayPacedAndReduceMotion verifies that hdsWorking paces on
// the display refresh (30 fps focused, ~10 fps background, 0 fps under Reduce
// Motion) via repaintParts without rebuilding the view or painting siblings.
func TestHdsWorkingDisplayPacedAndReduceMotion(t *testing.T) {
	p := theme.Dark()
	builds := 0
	siblingPaints := 0
	tt := ui.NewTester(func(c *ui.Context) {
		builds++
		ui.Row(c).Size(80, 40).Padding(8).Gap(8).Background(p.Sidebar).Children(func() {
			ui.Box(c.Key("probe")).Size(4, 4).Draw(func(pt *ui.Painter, r ui.Rect) {
				siblingPaints++
				pt.Fill(r, p.Sidebar, 0)
			})
			hdsWorking(c, p.MutedForeground, 12).Label("Working…")
		})
	}, 80, 40)
	tt.SetScale(2)
	tt.SetRefreshRate(120)
	tt.Frame()

	rect, ok := tt.Find("Working…")
	if !ok {
		t.Fatal("Working… element missing")
	}

	// Let initial frame settle, then sample across 500ms focused at 120Hz.
	tt.Advance(50 * time.Millisecond)
	builds0 := builds
	sib0 := siblingPaints
	distinct := 0
	prev := hdsCropRGBA(tt.Image(), rect, 2)
	for range 30 {
		tt.Advance(17 * time.Millisecond)
		cur := hdsCropRGBA(tt.Image(), rect, 2)
		if !bytes.Equal(prev, cur) {
			distinct++
			prev = cur
		}
	}
	if builds != builds0 {
		t.Fatalf("focused hdsWorking rebuilt view %d times, want 0", builds-builds0)
	}
	if siblingPaints != sib0 {
		t.Fatalf("focused hdsWorking triggered %d full repaints of sibling, want 0 (repaintParts)", siblingPaints-sib0)
	}
	if distinct < 13 || distinct > 17 {
		t.Fatalf("focused hdsWorking produced %d distinct frames over 30×17ms steps (want 15 at 30fps)", distinct)
	}

	// Unfocused window slows to background rate (~10 fps), still zero rebuilds.
	tt.SetFocused(false)
	tt.Advance(120 * time.Millisecond)
	builds0 = builds
	sib0 = siblingPaints
	bgChanges := 0
	prev = hdsCropRGBA(tt.Image(), rect, 2)
	for range 10 {
		tt.Advance(100 * time.Millisecond)
		cur := hdsCropRGBA(tt.Image(), rect, 2)
		if !bytes.Equal(prev, cur) {
			bgChanges++
			prev = cur
		}
	}
	if builds != builds0 || siblingPaints != sib0 {
		t.Fatalf("unfocused hdsWorking caused builds=%d siblingPaints=%d, want 0/0", builds-builds0, siblingPaints-sib0)
	}
	if bgChanges < 6 {
		t.Fatalf("unfocused hdsWorking only changed %d/10 times over 1s", bgChanges)
	}

	// Reduce Motion holds a single static frame and schedules nothing further.
	tt.SetFocused(true)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if tt.FramePending() {
		t.Fatal("Reduce Motion hdsWorking still has a pending frame")
	}
	still := hdsCropRGBA(tt.Image(), rect, 2)
	tt.Advance(500 * time.Millisecond)
	if !bytes.Equal(still, hdsCropRGBA(tt.Image(), rect, 2)) {
		t.Fatal("Reduce Motion hdsWorking changed pixels over time")
	}
}

// TestHdsDimmedWorkingRowUsesRepaintParts reproduces the Herdr sidebar layout
// with workspace cards (un-dimmed hdsWorking) above dimmed Working section
// rows (hdsUnitRows with dim=true). Every dimmed Working row must animate
// smoothly alongside workspace cards via repaintParts with zero view rebuilds
// and zero full-window repaints (no groupLayer wrapping hdsWorking).
func TestHdsDimmedWorkingRowUsesRepaintParts(t *testing.T) {
	p := theme.Dark()
	now := time.Now().UnixMilli()
	ws := herdr.Workspace{ID: "w1", Label: "magpie"}
	t1 := herdr.Tab{ID: "t1", WorkspaceID: "w1", Number: 1, Label: "yetone/magpie issue #9983"}
	p1 := herdr.Pane{ID: "p1", TabID: "t1", Agent: "claude", SessionID: "s1", AgentStatus: herdr.StatusWorking}
	t2 := herdr.Tab{ID: "t2", WorkspaceID: "w1", Number: 2, Label: "agy-tui"}
	p2 := herdr.Pane{ID: "p2", TabID: "t2", Agent: "omp", SessionID: "s2", AgentStatus: herdr.StatusWorking}
	snap := herdr.Snapshot{
		Workspaces: []herdr.Workspace{ws},
		Tabs:       []herdr.Tab{t1, t2},
		Panes:      []herdr.Pane{p1, p2},
	}
	sel := hdsSel{
		Host: &herdr.Host{ID: "h1"},
		State: herdr.State{
			Live:      true,
			Snapshot:  snap,
			MutedTabs: map[string]bool{"t1": true, "t2": true},
		},
	}
	rows := []herdr.Conversation{
		{Tab: t1, Pane: p1, Title: t1.Label, Key: "t1", Time: now},
		{Tab: t2, Pane: p2, Title: t2.Label, Key: "t2", Time: now},
	}

	a := &App{ctx: context.Background()}
	builds := 0
	siblingPaints := 0
	tt := ui.NewTester(func(c *ui.Context) {
		builds++
		ui.Column(c).FillWidth().FillHeight().Padding(8).Gap(6).Background(p.Sidebar).Children(func() {
			// Probe sibling (never requests repaint): counts full-window paints.
			ui.Box(c.Key("probe")).Size(2, 2).Draw(func(pt *ui.Painter, r ui.Rect) {
				siblingPaints++
				pt.Fill(r, p.Sidebar, 0)
			})
			// Un-dimmed workspace card spinner (tracked in rt.drawn).
			ui.Row(c.Key("ws-card")).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "magpie").FontSize(12).TextColor(p.Foreground)
				hdsWsSpin(c, p, 10)
			})
			// Production Working section rows (dim=true).
			a.hdsWorkingRows(c, p, sel, rows, false, "", now)
		})
	}, 280, 180)
	tt.SetScale(2)
	tt.SetRefreshRate(120)
	tt.Frame()

	// Settle any initial fade transitions.
	tt.Advance(250 * time.Millisecond)

	indicators := tt.FindAll("Working…")
	if len(indicators) != 2 {
		t.Fatalf("want 2 dimmed Working… indicators, got %d", len(indicators))
	}

	builds0 := builds
	sib0 := siblingPaints
	prev0 := hdsCropRGBA(tt.Image(), indicators[0], 2)
	prev1 := hdsCropRGBA(tt.Image(), indicators[1], 2)
	changes0, changes1 := 0, 0
	for range 20 {
		tt.Advance(17 * time.Millisecond)
		cur0 := hdsCropRGBA(tt.Image(), indicators[0], 2)
		cur1 := hdsCropRGBA(tt.Image(), indicators[1], 2)
		if !bytes.Equal(prev0, cur0) {
			changes0++
			prev0 = cur0
		}
		if !bytes.Equal(prev1, cur1) {
			changes1++
			prev1 = cur1
		}
	}
	if builds != builds0 {
		t.Fatalf("dimmed Working rows caused %d view rebuilds, want 0", builds-builds0)
	}
	if siblingPaints != sib0 {
		t.Fatalf("dimmed Working rows fell out of repaintParts (%d full paints), want 0", siblingPaints-sib0)
	}
	if changes0 < 8 || changes1 < 8 {
		t.Fatalf("dimmed Working indicators stalled: changes=(%d, %d) over 20×17ms steps, want >= 8 each", changes0, changes1)
	}

	// Hovering a dimmed Working row lifts it to full opacity cleanly, and
	// leaving settles back to dimmed repaintParts once fadeValue (150ms) and
	// sbLamp exponential decay (~730ms) finish.
	tt.Move(indicators[0].X-40, indicators[0].Y+indicators[0].H/2)
	tt.Advance(400 * time.Millisecond)
	tt.Move(1, 1)
	tt.Advance(900 * time.Millisecond)
	builds1 := builds
	sib1 := siblingPaints
	prevHov := hdsCropRGBA(tt.Image(), indicators[0], 2)
	changesAfter := 0
	for range 12 {
		tt.Advance(17 * time.Millisecond)
		cur := hdsCropRGBA(tt.Image(), indicators[0], 2)
		if !bytes.Equal(prevHov, cur) {
			changesAfter++
			prevHov = cur
		}
	}
	if builds != builds1 || siblingPaints != sib1 {
		t.Fatalf("after hover/unhover, dimmed Working rows left repaintParts: builds=+%d siblingPaints=+%d", builds-builds1, siblingPaints-sib1)
	}
	if changesAfter < 4 {
		t.Fatalf("after hover/unhover, dimmed Working indicator stalled: changes=%d/12", changesAfter)
	}
}
