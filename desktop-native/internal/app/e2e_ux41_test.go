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

// TestE2EUx41TurnIntoProject: a chat in a hidden temporary folder becomes
// a project from its thread's menu.
func TestE2EUx41TurnIntoProject(t *testing.T) {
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
	dir := t.TempDir()
	ws, err := c.WSCreateWorkspace(ctx, dir, "Temp Workspace", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.WSUpdateWorkspace(ctx, ws.ID, map[string]any{"isTemporary": true, "showInList": false}); err != nil {
		t.Fatal(err)
	}
	th, err := c.CreateThread(ctx, map[string]any{"title": "Pixel garden", "workspaceId": ws.ID})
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
		return a.connected && a.threadsReady && a.threadByID(th.ID) != nil && a.sb.workspaces != nil
	})
	if a.sbWorkspace(ws.ID) != nil {
		t.Fatal("the hidden temporary folder is listed")
	}
	a.navigate(th.ID)
	pjSettle(p, t, tt, 500*time.Millisecond)
	r, ok := tt.Find("Pixel garden")
	if !ok {
		t.Fatal("row not found")
	}
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	tt.RightClickAt(r.X+r.W/2, r.Y+r.H/2)
	pjSettle(p, t, tt, 400*time.Millisecond)
	shot(t, tt, "ux41-1-menu")
	if err := tt.Click("More"); err != nil { // the rarely used items sit in More
		t.Fatal(err)
	}
	pjSettle(p, t, tt, 300*time.Millisecond)
	if err := tt.Click("Turn into project"); err != nil {
		t.Fatal(err)
	}
	p.until(t, "project listed", 10*time.Second, tt, func() bool {
		w := a.sbWorkspace(ws.ID)
		return w != nil && w.Name == "Pixel garden" && !w.IsTemporary
	})
	p.until(t, "header renamed", 10*time.Second, tt, func() bool {
		w := a.cvThreadWorkspace()
		return w != nil && w.Name == "Pixel garden"
	})
	pjSettle(p, t, tt, 300*time.Millisecond)
	shot(t, tt, "ux41-2-created")
	if _, ok := tt.Find("Project created"); !ok {
		t.Fatal("no toast")
	}
	r, _ = tt.Find("Pixel garden")
	tt.RightClickAt(r.X+r.W/2, r.Y+r.H/2)
	pjSettle(p, t, tt, 400*time.Millisecond)
	if tt.Click("More") == nil {
		pjSettle(p, t, tt, 300*time.Millisecond)
	}
	if _, ok := tt.Find("Turn into project"); ok {
		t.Fatal("still offered once it is a project")
	}
}
