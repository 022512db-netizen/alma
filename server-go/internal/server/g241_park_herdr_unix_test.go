//go:build !windows

package server

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/routetest"
)

// TestG241ParkHerdr: after a park Go watches herdr again, and herdr coming
// up wakes Node as at an idle boot.
func TestG241ParkHerdr(t *testing.T) {
	oldPoll, oldIdle := herdrPoll, herdrIdlePoll
	herdrPoll, herdrIdlePoll = 20*time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() { herdrPoll, herdrIdlePoll = oldPoll, oldIdle })
	home, err := os.MkdirTemp("/tmp", "g241")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	s, wakes := watchServer(t, home)
	s.parkHerdr(ctx) // no database: nothing
	s.db = routetest.DB(t, `CREATE TABLE app_settings (id TEXT PRIMARY KEY, settings_data TEXT);`)
	s.Child.Demand("boot")
	if !s.Child.Park("idle") {
		t.Fatal("park")
	}
	s.parkHerdr(ctx)
	time.Sleep(200 * time.Millisecond)
	if w := wakes(); !slices.Equal(w, []string{"boot"}) {
		t.Fatalf("woken with herdr down: %v", w)
	}
	listenHerdr(t, filepath.Join(home, ".config", "herdr", "herdr.sock"))
	deadline := time.Now().Add(5 * time.Second)
	for !slices.Equal(wakes(), []string{"boot", "herdr online"}) {
		if time.Now().After(deadline) {
			t.Fatalf("wakes %v", wakes())
		}
		time.Sleep(20 * time.Millisecond)
	}
}
