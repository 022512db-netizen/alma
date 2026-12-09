package app

import (
	"fmt"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// Taichi94 (Windows 10, 125%): with the window about 1000px wide, the
// dock's tools in the conversation's title strip stopped folding into "…"
// and ran on under the window's own minimize and maximize, Browser under
// the Outputs & Sources button. Once the title and the meta took the whole
// row, the room left for the tools came out at or below zero, which the
// strip read as "not measured yet" and showed every tool. Every tool and
// the "…" must end before the Outputs & Sources button and the window's
// Minimize, at every width.
func TestStripToolsClearWindowControls(t *testing.T) {
	gwmGOOS = "windows"
	defer func() { gwmGOOS = "darwin" }()
	if gwmHideWindowControls() {
		t.Skip("window controls hidden here (ALMA_WINDOW_CONTROLS)")
	}
	for _, scale := range []float32{1, 1.25} {
		for _, sidebar := range []bool{true, false} {
			for _, win := range []int{560, 640, 720, 800, 880, 960, 1100} {
				name := fmt.Sprintf("scale%v/sidebar%v/win%d", scale, sidebar, win)
				a, tt := narrowApp(t, win, false)
				a.sidebarShown = sidebar
				tt.SetScale(scale)
				a.artS().railPinned = true
				for i := 0; i < 4; i++ {
					tt.Advance(500e6)
					tt.Frame()
				}
				var minX float32 = -1
				for _, r := range tt.FindAll(i18n.T("windowControls.minimize", "Minimize")) {
					if r.Y < 40 && (minX < 0 || r.X < minX) {
						minX = r.X
					}
				}
				if minX < 0 {
					t.Fatalf("%s: no window controls", name)
				}
				stop := minX
				if res, ok := tt.Find("Outputs & Sources"); ok && res.Y < 40 && res.X < stop {
					stop = res.X
				}
				if len(tbStripRects) == 0 {
					t.Fatalf("%s: no title strip tools (texts %q)", name, tt.Texts())
				}
				for i, r := range tbStripRects {
					if r.X+r.W > stop+0.5 {
						t.Errorf("%s: strip tool %d/%d %+v runs past %.1f (minimize %.1f)", name, i+1, len(tbStripRects), r, stop, minX)
					}
				}
			}
		}
	}
}

// WuSix (Windows 11): minimize, maximize and close stood taller than the
// title row's tools and 5px above them. They must be the tools' size and
// share their centre, with the dock closed (the title strip) or open (its
// header's Close panel).
func TestWindowControlsLineUpWithTitleRow(t *testing.T) {
	gwmGOOS = "windows"
	defer func() { gwmGOOS = "darwin" }()
	if gwmHideWindowControls() {
		t.Skip("window controls hidden here (ALMA_WINDOW_CONTROLS)")
	}
	for _, dock := range []bool{false, true} {
		a, tt := narrowApp(t, 1200, dock)
		a.artS().railPinned = true
		for i := 0; i < 4; i++ {
			tt.Advance(500e6)
			tt.Frame()
		}
		mins := tt.FindAll(i18n.T("windowControls.minimize", "Minimize"))
		if len(mins) == 0 {
			t.Fatalf("dock %v: no window controls", dock)
		}
		m := mins[0]
		var ref []float32 // centres of the row's tools
		if dock {
			for _, r := range tt.FindAll(i18n.T("windowControls.close", "Close")) {
				if r.Y < 40 && r.X < m.X {
					ref = append(ref, r.Y+r.H/2)
				}
			}
		} else {
			for _, r := range tbStripRects {
				ref = append(ref, r.Y+r.H/2)
				if r.H != m.H {
					t.Errorf("dock %v: minimize %vpx tall, the strip's tools %vpx", dock, m.H, r.H)
				}
			}
		}
		if len(ref) == 0 {
			t.Fatalf("dock %v: no tools beside the window controls", dock)
		}
		for _, cy := range ref {
			if d := m.Y + m.H/2 - cy; d > 0.75 || d < -0.75 {
				t.Errorf("dock %v: minimize centred at %.2f, the tool beside it at %.2f", dock, m.Y+m.H/2, cy)
			}
		}
	}
}
