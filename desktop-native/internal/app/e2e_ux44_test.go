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

// TestE2EUx44ProjectCard: the thread menu's Project card opens the card of
// the thread's project; a thread in no project has no such item.
func TestE2EUx44ProjectCard(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	old := cvLocalPath
	ls := filepath.Join(t.TempDir(), "ls.json")
	cvLocalPath = func() string { return ls }
	t.Cleanup(func() { cvLocalPath = old })
	ctx := context.Background()
	c := api.NewClient(base)
	ws, err := c.WSCreateWorkspace(ctx, t.TempDir(), "Lantern", "")
	if err != nil {
		t.Fatal(err)
	}
	th, err := c.CreateThread(ctx, map[string]any{"title": "Lantern wiring", "workspaceId": ws.ID})
	if err != nil {
		t.Fatal(err)
	}
	loose, err := c.CreateThread(ctx, map[string]any{"title": "Loose chat"})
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
		return a.connected && a.threadsReady && a.threadByID(th.ID) != nil && a.threadByID(loose.ID) != nil && a.sbWorkspace(ws.ID) != nil
	})
	a.navigate(loose.ID)
	pjSettle(p, t, tt, 500*time.Millisecond)
	menu := func(title string) {
		r, ok := tt.Find(title)
		if !ok {
			t.Fatalf("row %q not found", title)
		}
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
		tt.RightClickAt(r.X+r.W/2, r.Y+r.H/2)
		pjSettle(p, t, tt, 400*time.Millisecond)
	}
	if a.ux44Project(a.threadByID(loose.ID)) != "" {
		t.Fatal("a thread in no project offers a project card")
	}
	menu("Lantern wiring")
	shot(t, tt, "ux44-1-menu")
	if err := tt.Click("More"); err != nil { // the rarely used items sit in More
		t.Fatal(err)
	}
	pjSettle(p, t, tt, 300*time.Millisecond)
	if err := tt.Click("Project card"); err != nil {
		t.Fatal(err)
	}
	p.until(t, "card open", 10*time.Second, tt, func() bool {
		st := &a.pj().card
		return st.open && st.ws == ws.ID && st.data != nil
	})
	pjSettle(p, t, tt, 400*time.Millisecond)
	shot(t, tt, "ux44-2-card")
}
