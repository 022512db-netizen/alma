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

// TestE2EUx36MarkUnread: a thread's menu marks it unread (the dot comes
// back), then read again; the open thread keeps the dot while it stays open.
func TestE2EUx36MarkUnread(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	ctx := context.Background()
	c := api.NewClient(base)
	other, err := c.CreateThread(ctx, map[string]any{"title": "Later reading"})
	if err != nil {
		t.Fatal(err)
	}
	open, err := c.CreateThread(ctx, map[string]any{"title": "Open one"})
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
		return a.connected && a.threadsReady && a.threadByID(other.ID) != nil && a.threadByID(open.ID) != nil
	})
	a.navigate(open.ID)
	pjSettle(p, t, tt, 500*time.Millisecond)

	r, ok := tt.Find("Later reading")
	if !ok {
		t.Fatal("row not found")
	}
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	tt.RightClickAt(r.X+r.W/2, r.Y+r.H/2)
	pjSettle(p, t, tt, 400*time.Millisecond)
	shot(t, tt, "ux36-1-menu")
	if err := tt.Click("Mark as Unread"); err != nil {
		t.Fatal(err)
	}
	pjSettle(p, t, tt, 400*time.Millisecond)
	if !a.unread[other.ID] {
		t.Fatal("not marked unread")
	}
	tt.Move(640, 400)
	pjSettle(p, t, tt, 400*time.Millisecond)
	shot(t, tt, "ux36-2-dot")

	tt.RightClickAt(r.X+r.W/2, r.Y+r.H/2)
	pjSettle(p, t, tt, 400*time.Millisecond)
	if err := tt.Click("Mark as Read"); err != nil {
		t.Fatal(err)
	}
	pjSettle(p, t, tt, 400*time.Millisecond)
	if a.unread[other.ID] {
		t.Fatal("still unread")
	}

	// ux37: Copy → Conversation puts the thread on the clipboard as Markdown.
	var clip string
	ux37Clip = func(s string) { clip = s }
	tt.RightClickAt(r.X+r.W/2, r.Y+r.H/2)
	pjSettle(p, t, tt, 400*time.Millisecond)
	if err := tt.Click("Copy"); err != nil {
		t.Fatal(err)
	}
	pjSettle(p, t, tt, 400*time.Millisecond)
	shot(t, tt, "ux37-copy-menu")
	if err := tt.Click("Conversation"); err != nil {
		t.Fatal(err)
	}
	p.until(t, "copied", 10*time.Second, tt, func() bool { return clip != "" })
	if clip != "# Later reading\n" {
		t.Fatalf("clip %q", clip)
	}

	palHooks["action:mark-unread"](a)
	pjSettle(p, t, tt, 300*time.Millisecond)
	if !a.unread[open.ID] || ux36Held != open.ID {
		t.Fatal("open thread not held unread")
	}
	a.navigate(other.ID)
	p.until(t, "navigate", 10*time.Second, tt, func() bool { return a.current == other.ID })
	a.navigate(open.ID)
	p.until(t, "back", 10*time.Second, tt, func() bool { return a.current == open.ID })
	if a.unread[open.ID] {
		t.Fatal("opening it again should read it")
	}
}
