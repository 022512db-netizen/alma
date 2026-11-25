//go:build contract

package contract

import (
	"os"
	"strings"
	"testing"
)

// G23: POST /api/update/check and /api/update/download with no native host
// where auto-update is unsupported (no update config: every contract run)
// are the headless updater's fixed answers. A lazy Go server gives them
// while Node is idle — FRESH, without starting it — and they must be the
// ones Node gives once it is up. A supported updater would start a real
// check or download, so the test stops there.
//
//	ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtG23UpdateNoHostIdle$' sh server-go/scripts/contract.sh go
func TestCtG23UpdateNoHostIdle(t *testing.T) {
	c := newClient(t)
	fresh := os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_LAZY_FRESH") == "1"
	logPath := os.Getenv("ALMA_CT_SERVER_LOG")
	if info := c.get("/api/update/status").Want(200).Obj(); info["autoUpdateSupported"] != false {
		t.Skipf("auto-update is supported here (%v): check and download would run the real updater", info)
	}
	ops := func() (string, string) {
		ch := c.post("/api/update/check", nil).Want(200)
		assertShape(t, "check", ch.Obj(), obj{"status": "unsupported", "message": "Auto-update is only available for distribution builds."})
		dl := c.post("/api/update/download", nil).Want(200)
		assertShape(t, "download", dl.Obj(), obj{"success": false, "error": "Auto-update is only available for distribution builds."})
		return string(ch.Body), string(dl.Body)
	}
	c1, d1 := ops()
	if fresh && logPath != "" {
		g21NoNode(t, logPath, "update check and download")
		for _, needle := range []string{"[update-g23] check with no host answered in Go", "[update-g23] download with no host answered in Go"} {
			if b, _ := os.ReadFile(logPath); !strings.Contains(string(b), needle) {
				t.Errorf("no %q in the server log", needle)
			}
		}
	}
	ctG22WakeNode(c)
	c2, d2 := ops()
	if c1 != c2 || d1 != d2 {
		t.Fatalf("idle answers %s %s, Node's %s %s", c1, d1, c2, d2)
	}
}
