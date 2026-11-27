//go:build contract

package contract

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestCtHerdrCoreStart (herdr P1c): an installed Herdr Core that is not
// running is started at boot, once. contract.sh's core seed is a stub
// herdr-core that logs its arguments to core-start.log and takes 1 s. In
// node mode Node's boot autostart runs it; a fresh lazy go server runs it
// with Node left down, and a Node woken right after (by /api/herdr/info)
// does not run it again. Then the core comes up (a fake on
// $XDG_RUNTIME_DIR/herdr-core/default.sock) and herdr is online. Run alone:
//
//	CT_G23_BOOT=core CT_RUN='^TestCtHerdrCoreStart$' sh server-go/scripts/contract.sh node
//	CT_G23_BOOT=core ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtHerdrCoreStart$' sh server-go/scripts/contract.sh go
func TestCtHerdrCoreStart(t *testing.T) {
	if os.Getenv("CT_G23_BOOT") != "core" || os.Getenv("ALMA_CT_DATA") == "" {
		t.Skip("needs contract.sh's CT_G23_BOOT=core seed")
	}
	home := filepath.Dir(os.Getenv("ALMA_CT_DATA"))
	logPath := os.Getenv("ALMA_CT_SERVER_LOG")
	lazy := os.Getenv("ALMA_CT_SERVER") == "go" && os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_LAZY_FRESH") == "1"
	starts := func() string { b, _ := os.ReadFile(filepath.Join(home, "core-start.log")); return string(b) }
	c := newClient(t)
	c.get("/api/health").Want(200)
	eventually(t, 30*time.Second, "the core's start", func() bool { return starts() != "" })
	if lazy {
		g21NoNode(t, logPath, "herdr core started by Go")
	}
	// A client asks about herdr while the core is starting: Node wakes.
	c.get("/api/herdr/info").Want(200)
	time.Sleep(8 * time.Second)
	if got := starts(); got != "server start\n" {
		t.Fatalf("herdr-core ran %q, want one `server start`", got)
	}
	fakeHerdrSocket(t, filepath.Join(home, "run", "herdr-core", "default.sock"))
	eventually(t, 60*time.Second, "herdr online", func() bool {
		r := c.get("/api/herdr/info")
		return r.Status == 200 && dig(r.Obj(), "online") == true
	})
	if got := starts(); got != "server start\n" {
		t.Fatalf("herdr-core ran %q after it came up", got)
	}
	if lazy {
		b, _ := os.ReadFile(logPath)
		if !strings.Contains(string(b), "[GoLazy] herdr core start: "+filepath.Join(home, ".local", "bin", "herdr-core")) {
			t.Fatal("Go did not log its core start")
		}
	}
}
