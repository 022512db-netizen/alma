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

// TestE2EUx39ProjectScope: a thread's menu filters the list to its
// project; the footer pill shows them all again.
func TestE2EUx39ProjectScope(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	old := cvLocalPath
	ls := filepath.Join(t.TempDir(), "ls.json")
	cvLocalPath = func() string { return ls }
	t.Cleanup(func() { cvLocalPath = old; ux39Scope, ux39Loaded = "", false })
	ctx := context.Background()
	c := api.NewClient(base)
	dir := t.TempDir()
	ws, err := c.WSCreateWorkspace(ctx, dir, "Orbit", "")
	if err != nil {
		t.Fatal(err)
	}
	in, err := c.CreateThread(ctx, map[string]any{"title": "In orbit", "workspaceId": ws.ID})
	if err != nil {
		t.Fatal(err)
	}
	loose, err := c.CreateThread(ctx, map[string]any{"title": "Loose one"})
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
		return a.connected && a.threadsReady && a.threadByID(in.ID) != nil && a.threadByID(loose.ID) != nil && a.sbWorkspace(ws.ID) != nil
	})
	if th := a.threadByID(in.ID); th.WorkspaceID == nil || *th.WorkspaceID != ws.ID {
		t.Fatalf("thread not in the project: %v", th.WorkspaceID)
	}
	a.navigate(in.ID)
	pjSettle(p, t, tt, 500*time.Millisecond)

	r, ok := tt.Find("In orbit")
	if !ok {
		t.Fatal("row not found")
	}
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	tt.RightClickAt(r.X+r.W/2, r.Y+r.H/2)
	pjSettle(p, t, tt, 400*time.Millisecond)
	shot(t, tt, "ux39-1-menu")
	if err := tt.Click("Filter by Orbit"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second) // the rows' exit runs on the frame clock
	pjSettle(p, t, tt, 300*time.Millisecond)
	if _, ok := tt.Find("Loose one"); ok {
		t.Fatal("a thread outside the project is still listed")
	}
	if _, ok := tt.Find("In orbit"); !ok {
		t.Fatal("the project's thread left the list")
	}
	shot(t, tt, "ux39-2-scoped")
	// ux40: New thread in the project, from its thread's menu.
	r, _ = tt.Find("In orbit")
	tt.RightClickAt(r.X+r.W/2, r.Y+r.H/2)
	pjSettle(p, t, tt, 400*time.Millisecond)
	if err := tt.Click("New thread in Orbit"); err != nil {
		t.Fatal(err)
	}
	p.until(t, "new thread in the project", 10*time.Second, tt, func() bool {
		th := a.threadByID(a.current)
		return a.current != in.ID && th != nil && th.WorkspaceID != nil && *th.WorkspaceID == ws.ID
	})
	pjSettle(p, t, tt, 300*time.Millisecond)
	shot(t, tt, "ux40-new-in-project")
	if err := tt.Click("Orbit"); err != nil { // ux42: the footer's filter
		t.Fatal(err)
	}
	pjSettle(p, t, tt, 400*time.Millisecond)
	if err := tt.Click("All projects"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	pjSettle(p, t, tt, 300*time.Millisecond)
	if _, ok := tt.Find("Loose one"); !ok {
		t.Fatal("Show all did not bring the list back")
	}
	if a.ux39Active() != "" {
		t.Fatal("scope still set")
	}
}
