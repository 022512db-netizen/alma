//go:build e2e

package app

import (
	"bytes"
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The space chips sit under a Workspaces group header, as Today heads its
// rows, so they read as the list of workspaces they filter to.
func TestHdsWorkspaceBarHead(t *testing.T) {
	fake := hdsFakeHerdr(t)
	a, p, tt := hdtE2E(t, 280, 420, func(a *App, c *ui.Context, pal *theme.Palette) {
		if a.hds.reg == nil {
			return
		}
		sel := a.hdsSelected()
		ui.Column(c).Width(280).FillHeight().Background(pal.Sidebar).Children(func() {
			a.hdsHeader(c, pal, sel)
			a.hdsNav(c, pal, sel)
		})
	})
	a.post = func(fn func()) { p.post(func() { fn(); tt.Frame() }) }
	a.hdsConnect(fake)
	for end := time.Now().Add(10 * time.Second); ; {
		hdtSettle(p, tt, 100*time.Millisecond)
		if a.hds.reg != nil {
			if sel := a.hdsSelected(); sel.Store != nil && sel.State.Live && len(sel.State.Snapshot.Panes) == 5 {
				break
			}
		}
		if time.Now().After(end) {
			t.Fatal("herdr never went live")
		}
	}
	hdtSettle(p, tt, 2*time.Second)
	head, ok := tt.Find("Workspaces")
	if !ok {
		t.Fatalf("no Workspaces header: %q", tt.Texts())
	}
	all, ok := tt.Find("All")
	if !ok {
		t.Fatalf("no All chip: %q", tt.Texts())
	}
	if head.Y+head.H > all.Y || head.Y+head.H < all.Y-12 {
		t.Fatalf("header %v is not just above the chips %v", head, all)
	}
	if dir := os.Getenv("ALMA_SETTINGS_SHOTS"); dir != "" {
		var b bytes.Buffer
		png.Encode(&b, tt.Image())
		os.WriteFile(dir+"/hds-ws-head.png", b.Bytes(), 0o644)
	}
}
