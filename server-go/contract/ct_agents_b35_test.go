//go:build contract

package contract

import (
	"encoding/json"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// B35: the /api/agents routes, byte for byte. contract.sh seeds the
// subagent tasks (ids ct-agent-*) and their JSONL logs before boot; this test
// puts a fake `which` and fake agent binaries first on PATH, and subagent
// rows for ct-agent-db in the database. Normalized: the running task's
// runMinutes (checked against the request's clock), the completedAt the
// startup cleanup stamps, and the sandbox path.

const b35FakeWhich = `#!/bin/sh
d=$(dirname "$0")/agents
case "$1" in
acpx) exit 1 ;;
claude) printf '   \n\t\n' ;;
codex) printf ' %s/codex\r\n/elsewhere/codex\n' "$d" ;;
opencode) printf '%s/opencode\n' "$d" ;;
pi) printf '%s/pi\n' "$d" ;;
*) exec /usr/bin/which "$@" ;;
esac
`

var b35RunMinutes = regexp.MustCompile(`"runMinutes":(-?\d+|null)`)

func TestCtAgentsB35(t *testing.T) {
	c := newClient(t)
	sandbox := b33Sandbox(t)
	ghdir := filepath.Join(sandbox, "ghbin")
	b33WriteExec(t, filepath.Join(ghdir, "which"), b35FakeWhich)
	b33WriteExec(t, filepath.Join(ghdir, "agents", "codex"), "#!/bin/sh\nprintf 'codex-cli 0.9.1\\n'\n")
	b33WriteExec(t, filepath.Join(ghdir, "agents", "opencode"), "#!/bin/sh\necho nope >&2\nexit 3\n")
	b33WriteExec(t, filepath.Join(ghdir, "agents", "pi"), "#!/bin/sh\nprintf '  pi v1.2 \\302\\240\\n'\n")

	db := ctDB(t)
	ctExec(t, db, `INSERT INTO chat_threads (id, title, created_at, updated_at) VALUES ('ct-agent-db', 'B35 subagents', '2026-01-09T00:00:00.000Z', '2026-01-09T00:00:00.000Z')`)
	t.Cleanup(func() {
		ctExec(t, db, `DELETE FROM chat_messages WHERE thread_id = 'ct-agent-db'`)
		ctExec(t, db, `DELETE FROM chat_threads WHERE id = 'ct-agent-db'`)
	})
	long := strings.Repeat("c", 1998) + "😀😀" // cut at 2000 UTF-16 units, between the two
	for _, m := range []struct{ id, tc, msg, ts string }{
		{"ct-agent-m2", "tc-1", `{"id":"ct-agent-m2","role":"assistant","parts":[{"type":"text","text":"first"},{"type":"tool-bash","state":"done"},{"type":"text","text":"second"},{"type":"text","text":7}]}`, "2026-01-09T00:00:02.000Z"},
		{"ct-agent-m1", "tc-1", `{"id":"ct-agent-m1","role":"user","parts":[{"type":"text","text":"` + long + `"}]}`, "2026-01-09T00:00:01.000Z"},
		{"ct-agent-m3", "", `{"id":"ct-agent-m3","role":"assistant","parts":[{"type":"text","text":"not a subagent's"}]}`, "2026-01-09T00:00:03.000Z"},
		{"ct-agent-m4", "tc-2", `{"id":"ct-agent-m4","role":"assistant"}`, "2026-01-09T00:00:04.000Z"},
	} {
		var tc any
		if m.tc != "" {
			tc = m.tc
		}
		ctExec(t, db, `INSERT INTO chat_messages (id, thread_id, parent_tool_call_id, message, timestamp, created_at, updated_at) VALUES (?, 'ct-agent-db', ?, ?, ?, ?, ?)`,
			m.id, tc, m.msg, m.ts, m.ts, m.ts)
	}

	rec := &b32Rec{}
	rec.repl = append(rec.repl, sandbox, "<SANDBOX>")

	// route: GET /api/agents
	before := time.Now()
	res := c.get("/api/agents")
	after := time.Now()
	if res.Status != 200 {
		t.Fatalf("GET /api/agents: %d %s", res.Status, res.Body)
	}
	var list struct {
		Running []struct {
			ID         string
			CreatedAt  string
			RunMinutes float64
		}
		Recent []struct {
			ID          string
			CompletedAt string
		}
	}
	if err := json.Unmarshal(res.Body, &list); err != nil {
		t.Fatal(err)
	}
	for _, r := range list.Running {
		if !strings.HasPrefix(r.ID, "ct-agent-") {
			t.Fatalf("a task the suite did not seed: %s", r.ID)
		}
		created, err := time.Parse(time.RFC3339Nano, r.CreatedAt)
		if err != nil {
			t.Fatal(err)
		}
		lo := b34JSRound(float64(before.Sub(created).Milliseconds()) / 60000)
		hi := b34JSRound(float64(after.Sub(created).Milliseconds()) / 60000)
		if m := int64(r.RunMinutes); m < lo || m > hi {
			t.Fatalf("%s runMinutes %d not in [%d, %d]", r.ID, m, lo, hi)
		}
	}
	for _, r := range list.Recent {
		if !strings.HasPrefix(r.ID, "ct-agent-") {
			t.Fatalf("a task the suite did not seed: %s", r.ID)
		}
		if r.ID == "ct-agent-resumed" || r.ID == "ct-agent-running" || r.ID == "ct-agent-created" { // 530f4837a: resumed too
			rec.repl = append(rec.repl, r.CompletedAt, "<CLEANED>")
		}
	}
	res.Body = b35RunMinutes.ReplaceAll(res.Body, []byte(`"runMinutes":"<N>"`))
	rec.resp("GET /api/agents", res, false)

	// route: GET /api/agents/tasks/:taskId
	for _, id := range []string{"ct-agent-resumed", "ct-agent-running", "ct-agent-created", "ct-agent-done", "ct-agent-fail",
		"ct-agent-fail2", "ct-agent-emoji", "ct-agent-jsonl", "ct-agent-badlog", "ct-agent-db", "ct-agent-ctx", "ct-agent-parent",
		"ct-agent-odd", "ct-agent-none"} {
		rec.resp("GET "+id, c.get("/api/agents/tasks/"+esc(id)), false)
	}
	// route: POST /api/agents/tasks/:taskId/resume
	for _, id := range []string{"ct-agent-resumed", "ct-agent-done", "ct-agent-ctx", "ct-agent-parent", "ct-agent-none"} {
		rec.resp("POST resume "+id, c.post("/api/agents/tasks/"+esc(id)+"/resume", nil), false)
	}
	rec.line("lines %s", strconv.Itoa(len(rec.lines)))
	goldenCompare(t, "agents-b35.golden.txt", rec.lines)
}
