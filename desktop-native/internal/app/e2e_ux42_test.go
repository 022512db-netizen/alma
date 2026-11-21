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

// TestE2EUx42ScopePicker: the footer's filter keeps the list to one
// project, Shift+click adds another, All projects shows every thread.
func TestE2EUx42ScopePicker(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	old := cvLocalPath
	ls := filepath.Join(t.TempDir(), "ls.json")
	cvLocalPath = func() string { return ls }
	t.Cleanup(func() { cvLocalPath = old; ux39Scope, ux39Loaded = "", false; ux42 = ux42State{} })
	ctx := context.Background()
	c := api.NewClient(base)
	mk := func(name, title string) *api.Thread {
		ws, err := c.WSCreateWorkspace(ctx, t.TempDir(), name, "")
		if err != nil {
			t.Fatal(err)
		}
		th, err := c.CreateThread(ctx, map[string]any{"title": title, "workspaceId": ws.ID})
		if err != nil {
			t.Fatal(err)
		}
		return th
	}
	ta, tb, tc := mk("Atlas", "Atlas notes"), mk("Beacon", "Beacon notes"), mk("Comet", "Comet notes")
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	a.Connect(base)
	t.Cleanup(a.Close)
	p.until(t, "connect", 20*time.Second, tt, func() bool {
		return a.connected && a.threadsReady && a.threadByID(tc.ID) != nil && len(a.ux42Projects("")) >= 3
	})
	pjSettle(p, t, tt, 500*time.Millisecond)
	if err := tt.Click("Workspaces and projects"); err != nil {
		t.Fatal(err)
	}
	pjSettle(p, t, tt, 400*time.Millisecond)
	shot(t, tt, "ux42-1-open")
	if err := ux72ClickLast(tt, "Atlas"); err != nil { // e2e_ux72_test.go: the list's, not a row's tag
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	pjSettle(p, t, tt, 300*time.Millisecond)
	if _, ok := tt.Find("Beacon notes"); ok {
		t.Fatal("another project's thread still listed")
	}
	if err := ux72ClickLast(tt, "Atlas"); err != nil { // the pill now
		t.Fatal(err)
	}
	pjSettle(p, t, tt, 400*time.Millisecond)
	if err := tt.ClickWith(ui.Shift, "Beacon"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	pjSettle(p, t, tt, 300*time.Millisecond)
	shot(t, tt, "ux42-2-two")
	if !ux42.open {
		t.Fatal("Shift+click closed the list")
	}
	if !a.ux39In(*a.threadByID(ta.ID).WorkspaceID) || !a.ux39In(*a.threadByID(tb.ID).WorkspaceID) || a.ux39In(*a.threadByID(tc.ID).WorkspaceID) {
		t.Fatalf("scope %q", ux39Scope)
	}
	if _, ok := tt.Find("2 projects"); !ok {
		t.Fatal("the pill does not count two projects")
	}
	if err := tt.Click("All projects"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	pjSettle(p, t, tt, 300*time.Millisecond)
	if _, ok := tt.Find("Comet notes"); !ok {
		t.Fatal("All projects did not bring the list back")
	}
}
