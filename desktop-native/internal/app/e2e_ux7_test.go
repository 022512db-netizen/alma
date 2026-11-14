//go:build e2e

package app

import (
	"os"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestE2EUx7: a deleted thread can be undone from its toast; left alone,
// the delete reaches the server once the toast has gone.
func TestE2EUx7(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "connect", 20*time.Second, tt, func() bool { return a.connected && a.threadsReady })
	th, err := a.client.CreateThread(a.ctx, map[string]any{"title": "Quarterly planning notes"})
	if err != nil {
		t.Fatal(err)
	}
	has := func() bool { return slices.ContainsFunc(a.threads, func(x api.Thread) bool { return x.ID == th.ID }) }
	p.until(t, "thread", 10*time.Second, tt, has)
	a.navigate(th.ID)
	tt.Frame()
	a.deleteThread(th.ID)
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		for i := 0; i < 30; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
		name := "light"
		if dark {
			name = "dark"
		}
		shot(t, tt, "ux7-deleted-"+name)
	}
	if err := tt.Click("Undo"); err != nil {
		t.Fatalf("%v: %v", err, tt.Texts())
	}
	p.until(t, "back", 10*time.Second, tt, func() bool { return has() && a.current == th.ID })

	tt.Move(600, 500) // off the toast: hovering holds it, as sonner's does
	a.deleteThread(th.ID)
	gone := func() bool {
		ts, err := a.client.Threads(a.ctx, false)
		return err == nil && !slices.ContainsFunc(ts, func(x api.Thread) bool { return x.ID == th.ID })
	}
	time.Sleep(300 * time.Millisecond)
	if gone() {
		t.Fatal("deleted on the server while Undo was still offered")
	}
	end := time.Now().Add(15 * time.Second)
	for time.Now().Before(end) && !gone() {
		select {
		case fn := <-p.ch:
			fn()
		default:
		}
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
		time.Sleep(20 * time.Millisecond)
	}
	if !gone() {
		t.Fatal("never deleted on the server")
	}
}
