//go:build e2e

package app

// The conversation's title strip (tb_strip.go): the breadcrumb at its
// start, the meta and the dock's tools at its end, no rail over the
// messages.

import (
	"bytes"
	"encoding/json"
	"math"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestE2ETbStrip shoots a project thread at 1800x900 with the dock closed,
// a tool's tip, the dock open, and a narrow window whose tools fold into
// "…".
func TestE2ETbStrip(t *testing.T) {
	a, p, tt, _ := msgE2EStart(t, polSeed())
	defer a.Close()
	base := os.Getenv("ALMA_E2E_URL")
	var ws struct{ ID string }
	artPostJSON(t, base, "/api/workspaces", map[string]any{"path": artSeedRepo(t), "name": "alma"}, &ws)
	b, _ := json.Marshal(map[string]any{"workspaceId": ws.ID})
	req, _ := http.NewRequest(http.MethodPut, base+"/api/threads/pol-tl-light", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if resp, err := http.DefaultClient.Do(req); err != nil {
		t.Fatal(err)
	} else {
		resp.Body.Close()
	}
	a.sbFetchWorkspaces() // the Projects list, with the new workspace
	a.sbFetchThreads()
	tt.SetSize(1800, 900)
	polOpen(t, a, p, tt, "pol-tl-light", 16)
	p.until(t, "project crumb", 10*time.Second, tt, func() bool {
		return a.threadProjectWS("pol-tl-light") != nil && a.artReady() && len(tbStripRects) > 1
	})
	tt.Move(900, 500)
	tt.Advance(900 * time.Millisecond)
	p1Shot(t, a, p, tt, "tb-closed")
	var title ui.Rect // the breadcrumb's, not the sidebar row's
	for _, r := range tt.FindAll("Go modules") {
		if r.Y < cvTitleH && (title.H == 0 || r.Y < title.Y) {
			title = r
		}
	}
	if title.H == 0 {
		t.Error("the breadcrumb does not show the title")
	}
	// The meta's words sit on the title's line, its buttons are the
	// tools' size (Discord: WuSix: they were smaller and rode higher).
	for _, s := range tt.Texts() {
		if !strings.HasSuffix(s, " messages") {
			continue
		}
		if r, ok := tt.Find(s); ok && title.H > 0 {
			if d := (r.Y + r.H/2) - (title.Y + title.H/2); math.Abs(float64(d)) > 1 {
				t.Errorf("%q is %vpt off the title's line", s, d)
			}
		}
	}
	for _, s := range tt.Texts() {
		if !strings.HasPrefix(s, "Run an action") && !strings.HasPrefix(s, "Open in ") {
			continue
		}
		if r, ok := tt.Find(s); ok && (r.H != tbToolW || r.W != tbToolW) {
			t.Errorf("%q is %vx%v, not a tool's %v", s, r.W, r.H, tbToolW)
		}
	}
	if len(tbStripRects) < len(a.artS().tabs())+1 {
		t.Errorf("strip tools: %d buttons for %d tabs", len(tbStripRects), len(a.artS().tabs()))
	}
	// Nothing of the dock floats over the messages' right edge any more.
	for _, r := range tbStripRects {
		if r.Y > topBarH {
			t.Errorf("a strip tool at y %v, below the title row", r.Y)
		}
		// As far from the hairline under the strip as from the window's top.
		if above, below := r.Y, cvTitleH-(r.Y+r.H); math.Abs(float64(above-below)) > 1 {
			t.Errorf("a strip tool %v above and %v below: not centred between the window's top and the hairline", above, below)
		}
	}

	x, y := artRailButtonAt(0)
	tt.Move(x, y)
	tt.Advance(900 * time.Millisecond)
	p1Shot(t, a, p, tt, "tb-tip")

	tt.ClickAt(x, y)
	tt.Move(900, 500)
	tt.Advance(1200 * time.Millisecond)
	if !a.artS().open {
		t.Fatal("the strip's first tool did not open the dock")
	}
	p1Shot(t, a, p, tt, "tb-dock-open")
	a.artSetOpen(false)
	tt.Advance(900 * time.Millisecond)
	p1Shot(t, a, p, tt, "tb-closed-again")

	// Narrow: the tools that do not fit go into "…".
	tt.SetSize(640, 760)
	tt.Advance(900 * time.Millisecond)
	p1Shot(t, a, p, tt, "tb-narrow")
	if n := len(tbStripRects) - 1; n >= len(a.artS().tabs()) {
		t.Errorf("narrow: %d tools shown, none folded", n)
	}
	m := tbStripRects[len(tbStripRects)-1]
	tt.ClickAt(m.X+m.W/2, m.Y+m.H/2)
	tt.Advance(400 * time.Millisecond)
	p1Shot(t, a, p, tt, "tb-more")
	if !a.artS().stripMenuOpen {
		t.Error("\"…\" did not open its menu")
	}
}
