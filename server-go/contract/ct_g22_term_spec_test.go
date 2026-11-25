//go:build contract

package contract

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// G22: the terminal spec a lazy Go server makes while Node is idle — an
// exec session's shell, env and cwd (its `env` output), a tab's shell, the
// exec and create errors — must be what Node makes once a route only Node
// serves woke it, and the terminal_created / terminal_closed broadcasts of
// sessions opened while Node was idle must still reach /ws/threads, from Go
// while Node is idle and from Node (which got the session at its start)
// after. Only ALMA_LISTEN_PORT, the Node child's own port, is left out of
// the comparison. Run alone on a fresh lazy server the first answers are
// Go's; the /ws/threads it listens on is Go's alone only with G7's local
// hub (ALMA_GO_TURN_BEGIN=1), else the dial itself wakes Node:
//
//	ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 ALMA_GO_TURN_BEGIN=1 CT_RUN='^TestCtG22TermSpec$' sh server-go/scripts/contract.sh go
func TestCtG22TermSpec(t *testing.T) {
	c := newClient(t)
	fresh := os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_LAZY_FRESH") == "1"
	w := ctTermWorkspace(t, c)
	wid := str(w["id"])
	th := ctThread(t, c, map[string]any{"workspaceId": wid})
	tid := str(th["id"])
	bare := ctThread(t, c, nil)
	threads := wsDial(t, "/ws/threads")

	envOf := func() (string, string) {
		r := c.post("/api/terminal/exec", map[string]any{"command": "env | LC_ALL=C sort", "threadId": tid, "timeout": 20000}).Want(200).Obj()
		var keep []string
		for _, l := range strings.Split(strings.ReplaceAll(str(r["output"]), "\r", ""), "\n") {
			if !strings.HasPrefix(l, "ALMA_LISTEN_PORT=") {
				keep = append(keep, l)
			}
		}
		return str(r["sessionId"]), strings.Join(keep, "\n")
	}
	errs := func() []string {
		var out []string
		for _, b := range []map[string]any{
			{"command": "true", "workspaceId": "ct-g22-none"},
			{"command": "true", "threadId": str(bare["id"])},
			{"command": "true", "threadId": "ct-g22-none"},
		} {
			r := c.post("/api/terminal/exec", b)
			out = append(out, fmt.Sprint(r.Status, " ", string(r.Body)))
		}
		r := c.post("/api/terminal/create", map[string]any{"workspaceId": "ct-g22-none"})
		return append(out, fmt.Sprint(r.Status, " ", string(r.Body)))
	}
	// A tab: its terminal_created, and the shell it runs.
	tab := func() (string, any) {
		m := threads.mark()
		r := c.post("/api/terminal/create", map[string]any{"workspaceId": wid, "threadId": tid, "name": "g22"}).Want(200).Obj()
		sid := str(r["sessionId"])
		ev := threads.waitFor(m, 5*time.Second, "terminal_created", func(m map[string]any) bool {
			return m["type"] == "terminal_created" && dig(m, "data", "sessionId") == sid
		})
		assertShape(t, "terminal_created", ev["data"], obj{"threadId": tid, "workspaceId": wid, "sessionId": sid, "name": "g22", "remote": false})
		// The pty's foreground name, once the child has exec'd the shell.
		var proc any
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			if proc = termListed(t, c, sid)["process"]; proc != nil {
				break
			}
		}
		return sid, proc
	}
	closed := func(sid string) {
		m := threads.mark()
		c.del("/api/terminal/" + esc(sid)).Want(200)
		threads.waitFor(m, 5*time.Second, "terminal_closed", func(m map[string]any) bool {
			return m["type"] == "terminal_closed" && dig(m, "data", "sessionId") == sid
		})
	}

	execSid, env1 := envOf()
	errs1 := errs()
	tab1, shell1 := tab()
	gone, _ := tab()
	closed(gone) // opened and closed while Node is idle
	if log := os.Getenv("ALMA_CT_SERVER_LOG"); fresh && log != "" && os.Getenv("ALMA_GO_TURN_BEGIN") == "1" {
		g21NoNode(t, log, "terminal spec")
	}
	ctG22WakeNode(c)
	closed(tab1) // opened while Node was idle, closed with Node up
	c.del("/api/terminal/" + esc(execSid)).Want(200)
	_, env2 := envOf()
	t.Cleanup(func() {
		for _, s := range termSessions(t, c, "?workspaceId="+esc(wid)) {
			c.del("/api/terminal/" + esc(str(dig(s, "id"))))
		}
	})
	if env1 != env2 {
		t.Fatalf("exec env: idle\n%s\nNode's\n%s", env1, env2)
	}
	if !strings.Contains(env1, "TERM=xterm-256color") || !strings.Contains(env1, "ALMA_HEADLESS=1") || strings.Contains(env1, "ALMA_GO_BRIDGE_SECRET") {
		t.Fatalf("exec env: %s", env1)
	}
	if e2 := errs(); strings.Join(errs1, "\n") != strings.Join(e2, "\n") {
		t.Fatalf("errors: idle %q, Node's %q", errs1, e2)
	}
	if _, shell2 := tab(); shell1 != shell2 {
		t.Fatalf("tab shell: idle %v, Node's %v", shell1, shell2)
	}
}
