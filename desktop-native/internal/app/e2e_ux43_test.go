//go:build e2e

package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestE2EUx43FindItem: the thread menu's Find in thread opens that thread
// with its find bar.
func TestE2EUx43FindItem(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	ctx := context.Background()
	c := api.NewClient(base)
	other, err := c.CreateThread(ctx, map[string]any{"title": "Lookup target"})
	if err != nil {
		t.Fatal(err)
	}
	here, err := c.CreateThread(ctx, map[string]any{"title": "Where I am"})
	if err != nil {
		t.Fatal(err)
	}
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	a.Connect(base)
	t.Cleanup(a.Close)
	p.until(t, "connect", 20*time.Second, tt, func() bool {
		return a.connected && a.threadsReady && a.threadByID(other.ID) != nil && a.threadByID(here.ID) != nil
	})
	a.navigate(here.ID)
	pjSettle(p, t, tt, 500*time.Millisecond)
	r, ok := tt.Find("Lookup target")
	if !ok {
		t.Fatal("row not found")
	}
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	tt.RightClickAt(r.X+r.W/2, r.Y+r.H/2)
	pjSettle(p, t, tt, 400*time.Millisecond)
	shot(t, tt, "ux43-1-menu")
	if err := tt.Click("Find in thread"); err != nil {
		t.Fatal(err)
	}
	p.until(t, "find bar on the thread", 10*time.Second, tt, func() bool { return a.current == other.ID && a.find.open })
	pjSettle(p, t, tt, 400*time.Millisecond)
	shot(t, tt, "ux43-2-find")
	if !a.find.open || a.current != other.ID {
		t.Fatalf("find open %v on %q", a.find.open, a.current)
	}
}
