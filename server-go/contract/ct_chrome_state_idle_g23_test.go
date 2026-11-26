//go:build contract

package contract

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// TestCtChromeStateIdleG23: the Chrome extension connecting to a lazy go
// server whose Node is idle starts no Node (Go no longer pushes the state to
// Node's mirror then); the Node that starts afterwards pulls the state and
// has the extension connected:
//
//	ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtChromeStateIdleG23$' sh scripts/contract.sh go
//
// Other modes check the connection only (Node is up, or owns the relay).
var ctChromePulled = regexp.MustCompile(`\[ChromeRelay\] Node's mirror pulled the state: seq \d+, connected true`)

func TestCtChromeStateIdleG23(t *testing.T) {
	c := newClient(t)
	crSkipIfRealExtension(t, c)
	logf := os.Getenv("ALMA_CT_SERVER_LOG")
	fresh := os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_SERVER") == "go" && os.Getenv("ALMA_CT_LAZY_FRESH") == "1" && logf != ""
	readLog := func() string { b, _ := os.ReadFile(logf); return string(b) }
	if fresh && strings.Contains(readLog(), "[GoLazy] wake") {
		fresh = false // an earlier test woke this server's Node
	}
	// route: WS /ws/browser-relay
	crConnect(t, c)
	if !fresh {
		return
	}
	g21NoNode(t, logf, "the Chrome extension's connect")
	ctG22WakeNode(c)
	ctEventually(t, "Node's mirror pulled the connected state", func() bool {
		return ctChromePulled.MatchString(readLog())
	})
	if strings.Contains(readLog(), "[ChromeRelay] state to Node:") {
		t.Errorf("a state push to Node failed")
	}
}
