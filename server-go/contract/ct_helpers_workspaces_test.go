//go:build contract

// Helpers for workspace / git contract tests: temporary git repositories on
// the machine that runs the server (the suite and the server share a host)
// and workspaces registered for them.
package contract

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ctTempDir returns a fresh directory with symlinks resolved (macOS's
// /var → /private/var), so paths compare equal to what the server reports.
func ctTempDir(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// ctGit runs git in dir and returns its trimmed stdout, failing the test on
// error. Commits use a fixed identity; nothing reads the user's git config.
func ctGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := ctGitTry(dir, args...)
	if err != nil {
		t.Fatalf("git %s (in %s): %v\n%s", strings.Join(args, " "), dir, err, out)
	}
	return out
}

func ctGitTry(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=CT", "GIT_AUTHOR_EMAIL=ct@example.invalid",
		"GIT_COMMITTER_NAME=CT", "GIT_COMMITTER_EMAIL=ct@example.invalid",
	)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// ctWriteFile writes content to dir/rel, creating parent directories.
func ctWriteFile(t *testing.T, dir, rel, content string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// ctReadFile returns dir/rel's content ("" plus false when it is missing).
func ctReadFile(t *testing.T, dir, rel string) (string, bool) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
	if err != nil {
		return "", false
	}
	return string(b), true
}

// ctGitRepo creates a repository on branch main with a local identity (the
// server's own git commands run in it and need one) and one commit holding
// README.md.
func ctGitRepo(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(ctTempDir(t), "repo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	ctGit(t, dir, "init", "-q", "-b", "main")
	ctGit(t, dir, "config", "user.name", "CT")
	ctGit(t, dir, "config", "user.email", "ct@example.invalid")
	ctGit(t, dir, "config", "commit.gpgsign", "false")
	ctWriteFile(t, dir, "README.md", "# ct\n")
	ctGit(t, dir, "add", "README.md")
	ctGit(t, dir, "commit", "-q", "-m", "initial")
	return dir
}

// ctWorkspace registers dir as a workspace and deletes it when the test
// ends (register it before any thread that lives in it, so the thread's
// cleanup runs first and the workspace is deleted, not archived).
func ctWorkspace(t *testing.T, c *ctClient, dir string) map[string]any {
	t.Helper()
	w := c.post("/api/workspaces", map[string]any{"path": dir, "name": uniq("ct-ws")}).Want(201).Obj()
	id := str(w["id"])
	t.Cleanup(func() { c.del("/api/workspaces/" + esc(id)) })
	return w
}

// ctEventually polls fn until it returns true (a short alias of eventually
// with the suite's usual timeout).
func ctEventually(t *testing.T, what string, fn func() bool) {
	t.Helper()
	eventually(t, 10*time.Second, what, fn)
}
