//go:build !windows

package recorder

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// G227: Shutdown asks the daemon to stop and leaves the client usable.
func TestG227CUDaemonShutdown(t *testing.T) {
	bin := buildFakeCU(t)
	frames := t.TempDir()
	t.Setenv("ALMA_TEST_FAKECU_FRAMES", frames)
	ud, err := os.MkdirTemp("/tmp", "cu")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(ud)
	d := &CUDaemon{Helper: func() string { return bin }, UserData: filepath.Join(ud, "data")}
	defer d.Close()

	// Nothing held: nothing asked.
	d.Shutdown()
	if got := fakeLog(t, frames); len(got) != 0 {
		t.Fatalf("log %v", got)
	}
	sock, err := d.Ensure(false)
	if err != nil || sock != CUSocketPath(filepath.Join(ud, "data"), bin) {
		t.Fatalf("ensure %q %v", sock, err)
	}
	d.Shutdown()
	if got := strings.Join(fakeLog(t, frames), ","); got != "start,conn,cmd shutdown" {
		t.Fatal(got)
	}
	// The daemon exits: its socket stops answering.
	deadline := time.Now().Add(3 * time.Second)
	for {
		c, err := net.Dial("unix", sock)
		if err != nil {
			break
		}
		c.Close()
		if time.Now().After(deadline) {
			t.Fatal("daemon kept")
		}
		time.Sleep(20 * time.Millisecond)
	}
	// The next ask spawns one again.
	if _, err := d.Ensure(true); err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(strings.Join(fakeLog(t, frames), ","), "start"); got != 2 {
		t.Fatalf("starts %d", got)
	}
}
