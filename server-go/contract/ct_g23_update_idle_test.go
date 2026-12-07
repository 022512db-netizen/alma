//go:build contract

package contract

import (
	"os"
	"strings"
	"testing"
)

// G23: POST /api/update/check, /download and /install with no native host
// (and no self-updater: every contract run) are server.ts's fixed answers.
// A lazy Go server gives them while Node is idle — FRESH, without starting
// it — and they must be the ones Node gives once it is up.
//
//	ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtG23UpdateNoHostIdle$' sh server-go/scripts/contract.sh go
func TestCtG23UpdateNoHostIdle(t *testing.T) {
	c := newClient(t)
	fresh := os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_LAZY_FRESH") == "1"
	logPath := os.Getenv("ALMA_CT_SERVER_LOG")
	ops := func() (string, string) {
		ch := c.post("/api/update/check", nil).Want(200)
		assertShape(t, "check", ch.Obj(), obj{"status": "unavailable", "message": "Native updater host not connected"})
		dl := c.post("/api/update/download", nil).Want(200)
		assertShape(t, "download", dl.Obj(), obj{"success": false, "error": "Native updater host not connected"})
		in := c.post("/api/update/install", nil).Want(200)
		assertShape(t, "install", in.Obj(), obj{"status": "declined"})
		return string(ch.Body), string(dl.Body) + string(in.Body)
	}
	c1, d1 := ops()
	if fresh && logPath != "" {
		g21NoNode(t, logPath, "update check, download and install")
		for _, needle := range []string{"[update-g23] check with no host answered in Go", "[update-g23] download with no host answered in Go", "[update-g23] install with no host answered in Go"} {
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
