//go:build contract

package contract

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// TestCtTeamWSIdleG23 pins /ws/team's connect frame (a server hosting no
// team and a member of none) against Node, recorded in node mode
// (CT_UPDATE_GOLDEN=1), byte for byte: a lazy go server sends it while Node
// is idle. Then hosting is turned on (Node's), and the socket taken while
// Node was idle gets Node's broadcasts: the running team_status, and no
// second connect frame. A fresh lazy server starts no Node until then:
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestCtTeamWSIdleG23 sh scripts/contract.sh node
//	ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtTeamWSIdleG23$' sh scripts/contract.sh go
var ctTeamWSLastErr = regexp.MustCompile(`"lastError":"(?:[^"\\]|\\.)*"`)

func TestCtTeamWSIdleG23(t *testing.T) {
	c := newClient(t)
	logf := os.Getenv("ALMA_CT_SERVER_LOG")
	fresh := os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_SERVER") == "go" && os.Getenv("ALMA_CT_LAZY_FRESH") == "1"
	// A fresh server whose Node an earlier test already woke has Node's socket.
	if fresh && logf != "" {
		if b, _ := os.ReadFile(logf); strings.Contains(string(b), "[GoLazy] wake") {
			fresh = false
		}
	}
	// route: WS /ws/team
	ws := wsDial(t, "/ws/team")
	ws.waitFor(0, 5*time.Second, "team_status", isType("team_status"))
	time.Sleep(300 * time.Millisecond)
	raws := ws.rawSince(0)
	var lines []string
	for _, r := range raws {
		// A Node that already ran a member session (TestCtTeamMember's
		// rejected token) keeps that lastError in its TeamClient; a Node
		// not yet started, whose frame Go sends, has none.
		r = ctTeamWSLastErr.ReplaceAllString(r, `"lastError":null`)
		lines = append(lines, "connect: "+b22TS.ReplaceAllString(r, "<ts>"))
	}
	if fresh && logf != "" {
		g21NoNode(t, logf, "/ws/team")
	}
	mark := ws.mark()
	ctHostTeam(t, c)
	ws.waitFor(mark, 15*time.Second, "team_status running", func(m map[string]any) bool {
		return m["type"] == "team_status" && dig(m, "data", "running") == true
	})
	for _, m := range ws.since(mark) {
		if m["type"] == "team_status" && dig(m, "data", "joined") == false {
			t.Errorf("a second connect frame after hosting started: %v", m)
		}
	}
	lines = append(lines, "hosting: team_status running")
	out := strings.Join(lines, "\n") + "\n"
	golden := filepath.Join("testdata", "team-ws-idle-g23.golden.txt")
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
