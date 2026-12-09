package computeruse

import (
	"context"
	"errors"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// G147: herdr open-url's window list, from the helper over Go's own
// connection, null off macOS or without the helper.
func TestG147ScreenWindows(t *testing.T) {
	f := startFake(t)
	h := newHarness(t, f.path)
	ctx := context.Background()

	got, err := h.d.ScreenWindows(ctx)
	if err != nil || jsonx.MarshalString(got) != `[{"id":7,"app":"Finder","title":"Downloads","focused":true}]` {
		t.Fatal(jsonx.MarshalString(got), err)
	}
	f.mu.Lock()
	args := f.screenArgs
	f.mu.Unlock()
	if args != `{"icons":false,"thumb_width":0}` {
		t.Fatal(args)
	}
	if h.ensures != 1 {
		t.Fatal("ensures", h.ensures)
	}

	// isAvailable() false: no helper, or not macOS; nothing asked.
	h.info.HelperPath = nil
	if got, err := h.d.ScreenWindows(ctx); got != nil || err != nil {
		t.Fatal(got, err)
	}
	helper := "/h/AlmaComputerUse"
	h.info.HelperPath = &helper
	h.d.GOOS = "linux"
	if got, err := h.d.ScreenWindows(ctx); got != nil || err != nil {
		t.Fatal(got, err)
	}
	h.d.GOOS = "darwin"

	// The daemon's state unreadable, or no daemon to ask: open-url reads null.
	h.infoErr = errors.New("node gone")
	if _, err := h.d.ScreenWindows(ctx); err == nil {
		t.Fatal("no error")
	}
	h.infoErr = nil
	if _, err := (&Driver{GOOS: "darwin"}).ScreenWindows(ctx); err == nil {
		t.Fatal("no error without a daemon")
	}

	// A helper that cannot be reached.
	d := &Driver{GOOS: "darwin", Daemon: func(context.Context, bool) (nodebridge.CUDaemon, error) {
		return nodebridge.CUDaemon{HelperPath: &helper, SocketPath: f.path + ".none"}, nil
	}}
	if _, err := d.ScreenWindows(ctx); err == nil {
		t.Fatal("no error for an unreachable helper")
	}
}
