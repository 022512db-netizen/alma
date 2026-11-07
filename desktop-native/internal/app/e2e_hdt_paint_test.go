//go:build e2e

package app

// Origin 59ecfb21: a full-screen app's painted background fills the
// terminal view, not only the cells behind its text; a plain shell keeps
// the view's own.

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// hdtPaintSetup is the screen of a fake host serving screen.
func hdtPaintSetup(t *testing.T, screen string) *n3bScreenE2E {
	f := n3bScreenFixture(t)
	f.Screen, f.History = screen, screen
	h := &n3bHost{}
	srv := n3bFakeHost(t, f, h)
	sb := 200
	e := &n3bScreenE2E{h: h}
	e.pane = &hdtPane{HostID: herdr.LocalHostID, HostName: "This Mac", ID: "p1", AgentStatus: "idle", Scrollback: &sb,
		Backend: &herdr.Backend{HostID: herdr.LocalHostID, Base: srv.URL}}
	e.a, e.p, e.tt = hdtE2E(t, 1014, 742, func(a *App, c *ui.Context, pal *theme.Palette) {
		e.pal = pal
		ui.Column(c).Grow(1).FillHeight().Children(func() { a.hdtScreen(c, pal, e.pane) })
	})
	e.a.post = func(fn func()) { e.p.post(func() { fn(); e.tt.Frame() }) }
	return e
}

func TestE2EHdtScreenPaintFillsView(t *testing.T) {
	painted := ui.RGB(20, 20, 20)
	var rows []string
	for i := range 30 {
		rows = append(rows, "\x1b[48;2;20;20;20m  row "+itoa(i)+"\x1b[0m")
	}
	for _, tc := range []struct {
		name, screen string
		paint        bool
	}{
		{"painted", strings.Join(rows, "\n"), true},
		{"plain", "$ ls\na b c\n" + n3bPrompt, false},
	} {
		e := hdtPaintSetup(t, tc.screen)
		for _, scheme := range []string{"light", "dark"} {
			e.a.themeSetting = scheme
			e.tt.SetDark(scheme == "dark")
			e.ready(t)
			e.tt.Move(2, 2)
			hdtSettle(e.p, e.tt, 400*time.Millisecond)
			want := e.pal.Background
			if tc.paint {
				want = painted
			}
			img := e.tt.Image()
			// Past the rows' text, and in the view's padding below them.
			for _, at := range [][2]float32{{900, 300}, {5, 738}, {1005, 300}} {
				if c := n3bPx(img, at[0], at[1]); !n3bNear(c, want) {
					t.Errorf("%s %s: (%v, %v) = %v, want %v", tc.name, scheme, at[0], at[1], c, want)
				}
			}
			_, fg, _ := e.st().paintColors(e.pal)
			wantFg := e.pal.Foreground
			if tc.paint {
				wantFg = ui.RGB(230, 230, 230) // the text left in the default color, readable on it
			}
			if fg != wantFg {
				t.Errorf("%s %s: text color %v, want %v", tc.name, scheme, fg, wantFg)
			}
			shot(t, e.tt, "hdt-paint-"+tc.name+"-"+scheme)
		}
	}
}
