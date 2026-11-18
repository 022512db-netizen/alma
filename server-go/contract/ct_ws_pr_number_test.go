//go:build contract

package contract

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// GET /api/workspaces/:id/github/pr/:number (server.ts →
// getWorkspacePRByNumber; Go's workspaces.getPRByNumber), against the fake
// gh of TestCtWorkspacesGitHubB33: gh pr view gets Number(number), a failed
// gh is a 404 with its message, and an unknown workspace or a number that
// is not all digits a 404 "Not found". Recorded in node mode.
func TestCtWorkspacePRByNumber(t *testing.T) {
	c := newClient(t)
	sandbox := b33Sandbox(t)
	ghdir := filepath.Join(sandbox, "ghbin")
	b33WriteExec(t, filepath.Join(ghdir, "gh"), b33FakeGh)
	for _, f := range []string{"calls", "mode", "state"} {
		f := filepath.Join(ghdir, f)
		os.Remove(f)
		t.Cleanup(func() { os.Remove(f) })
	}
	set := func(name, v string) { os.WriteFile(filepath.Join(ghdir, name), []byte(v), 0o644) }

	repo := ctGitRepo(t)
	rec := &b32Rec{}
	rec.repl = append(rec.repl, filepath.Dir(repo), "<REPO>", sandbox, "<SANDBOX>")
	id := str(ctWorkspace(t, c, repo)["id"])
	rec.repl = append(rec.repl, id, "<WS>")
	p := "/api/workspaces/" + esc(id) + "/github/pr/"

	step := func(label string, res *ctResp) {
		t.Helper()
		rec.resp(label, res, true)
		calls, _ := os.ReadFile(filepath.Join(ghdir, "calls"))
		os.Remove(filepath.Join(ghdir, "calls"))
		for _, l := range strings.Split(strings.TrimRight(string(calls), "\n"), "\n") {
			if l != "" {
				rec.line("  gh %s", l)
			}
		}
	}

	// route: GET /api/workspaces/:id/github/pr/:number
	step("7", c.get(p+"7"))
	step("leading zeros", c.get(p+"007"))
	step("huge", c.get(p+"123456789012345678901234"))
	step("escaped digit", c.get(p+"%31%32"))
	step("not digits", c.get(p+"abc"))
	step("negative", c.get(p+"-1"))
	step("decimal", c.get(p+"1.5"))
	step("unknown workspace", c.get("/api/workspaces/nope/github/pr/7"))
	step("unknown workspace bad number", c.get("/api/workspaces/nope/github/pr/x"))
	step("refresh is not a number", c.get(p+"refresh"))
	set("state", "MERGED")
	step("merged", c.get(p+"8"))
	set("mode", "fail")
	step("gh fails", c.get(p+"7"))
	set("mode", "quiet")
	step("gh fails quietly", c.get(p+"7"))
	// Not JSON: JSON.parse's message is V8's, so Go hands it to Node (and
	// gh runs twice); not recorded.
	set("mode", "")

	goldenCompare(t, "ws-pr-number.golden.txt", rec.lines)
}
