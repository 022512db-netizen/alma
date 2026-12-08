//go:build contract

package contract

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestCtHerdrWSIdleG57 pins what /ws/herdr sends on connect on a machine
// with no herdr (the sandbox) against Node, recorded in node mode
// (CT_UPDATE_GOLDEN=1), byte for byte: a lazy go server sends it while Node
// is idle, and starts no Node for it:
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestCtHerdrWSIdleG57 sh scripts/contract.sh node
//	ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtHerdrWSIdleG57$' sh scripts/contract.sh go
func TestCtHerdrWSIdleG57(t *testing.T) {
	logf := os.Getenv("ALMA_CT_SERVER_LOG")
	fresh := os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_SERVER") == "go" && os.Getenv("ALMA_CT_LAZY_FRESH") == "1"
	if fresh && logf != "" {
		if b, _ := os.ReadFile(logf); strings.Contains(string(b), "[GoLazy] wake") {
			fresh = false
		}
	}
	var lines []string
	// route: WS /ws/herdr
	for _, p := range []string{"/ws/herdr?client=desktop&delta=1", "/ws/herdr?delta=1", "/ws/herdr"} {
		ws := wsDial(t, p)
		ws.waitFor(0, 5*time.Second, "migrate", isType("migrate"))
		time.Sleep(300 * time.Millisecond)
		for _, r := range ws.rawSince(0) {
			lines = append(lines, p+": "+r)
		}
	}
	if fresh && logf != "" {
		g21NoNode(t, logf, "/ws/herdr")
	}
	out := strings.Join(lines, "\n") + "\n"
	golden := filepath.Join("testdata", "herdr-ws-idle-g57.golden.txt")
	if os.Getenv("CT_UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(golden, []byte(out), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("golden:\n%s", out)
		return
	}
	want, _ := os.ReadFile(golden)
	if out != string(want) {
		t.Fatalf("differs from %s; got:\n%s\nwant:\n%s", golden, out, want)
	}
}
