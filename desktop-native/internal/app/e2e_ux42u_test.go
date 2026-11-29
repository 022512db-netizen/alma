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

// TestE2EUx42Unread: the workspace picker dots All, the workspace and the
// project that hold an unread chat, and Mark All as Read clears them.
func TestE2EUx42Unread(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	old := cvLocalPath
	ls := filepath.Join(t.TempDir(), "ls.json")
	cvLocalPath = func() string { return ls }
	t.Cleanup(func() {
		cvLocalPath = old
		ux39Scope, ux39Loaded = "", false
		ux72Active, ux72Loaded = "", false
		ux42 = ux42State{}
	})
	ctx := context.Background()
	c := api.NewClient(base)
	ws, err := c.WSCreateWorkspace(ctx, t.TempDir(), "Lantern", "")
	if err != nil {
		t.Fatal(err)
	}
	th, err := c.CreateThread(ctx, map[string]any{"title": "Lantern notes", "workspaceId": ws.ID})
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
		return a.connected && a.threadsReady && a.threadByID(th.ID) != nil && a.sbWorkspace(ws.ID) != nil
	})
	pjSettle(p, t, tt, 500*time.Millisecond)
	a.unread[th.ID] = true
	if err := tt.Click("Workspaces and projects"); err != nil {
		t.Fatal(err)
	}
	pjSettle(p, t, tt, 400*time.Millisecond)
	if !a.ux42Unread()[ws.ID] {
		t.Fatal("Lantern not unread")
	}
	shot(t, tt, "ux42u-1-dots")
	if err := tt.Click("Mark All as Read"); err != nil {
		t.Fatal(err)
	}
	pjSettle(p, t, tt, 300*time.Millisecond)
	if len(a.unread) != 0 {
		t.Fatalf("still unread: %v", a.unread)
	}
	shot(t, tt, "ux42u-2-read")
}
