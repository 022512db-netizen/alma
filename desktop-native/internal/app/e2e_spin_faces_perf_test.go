//go:build e2e

package app

import (
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestSpinCostFaces is TestSpinCost for the herdr pane (hdcMoSetup's,
// its fixture's chat) with two subagents working, their faces bobbing:
// faces-pill with the pill alone, faces with their card open.
func TestSpinCostFaces(t *testing.T) {
	if os.Getenv("MYGO_PERF") == "" {
		t.Skip("MYGO_PERF not set")
	}
	secs := 10
	if n, _ := strconv.Atoi(os.Getenv("SP_SECS")); n > 0 {
		secs = n
	}
	for _, open := range []bool{false, true} {
		mode := "faces-pill"
		if open {
			mode = "faces"
		}
		if m := os.Getenv("SP_MODE"); m != "" && m != mode {
			continue
		}
		m := hdcMoSetup(t)
		a := m.a
		view := func(c *ui.Context) {
			pl := a.palette(c)
			cgDocRoot(ui.Box(c).Fill().Background(pl.Background)).Children(func() {
				ui.Column(c.Key("hdc-e2e-main")).Fill().Padding(39, 0, 0, 266).Children(func() {
					a.hdcPane(c, pl)
				})
			})
		}
		spMeasure(t, mode, secs, view, 1280, 820, m.p.ch, func(tt *ui.Tester, drain func()) {
			m.p.until(t, "transcript", 20*time.Second, tt, func() bool { return tt.HasText("Keep the ledger merge-only") })
			tt.Move(640, 5)
			if open {
				for range 90 {
					drain()
					tt.Advance(16 * time.Millisecond)
				}
				if err := tt.Click("2 subagents working"); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
