package workspaces

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
)

func TestSanitizeWorkspaceName(t *testing.T) {
	for in, want := range map[string]string{
		"My Project":      "my-project",
		"--Alma__v2--":    "alma-v2",
		"项目 One":          "one",
		"İstanbul":        "i-stanbul",
		"":                "",
		"a...b  c":        "a-b-c",
		"UPPER-and-lower": "upper-and-lower",
	} {
		if got := sanitizeWorkspaceName(in); got != want {
			t.Errorf("sanitizeWorkspaceName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWorktreeName(t *testing.T) {
	re := regexp.MustCompile(`^[a-z]+-[a-z]+$`)
	for i := 0; i < 50; i++ {
		if n := worktreeName(); !re.MatchString(n) {
			t.Fatalf("worktreeName() = %q", n)
		}
	}
}

func TestDepProjectType(t *testing.T) {
	for _, tc := range []struct {
		files map[string]string
		want  string
	}{
		{map[string]string{"bun.lock": "", "package.json": "{}"}, "bun"},
		{map[string]string{"pnpm-lock.yaml": "", "yarn.lock": ""}, "pnpm"},
		{map[string]string{"yarn.lock": ""}, "yarn"},
		{map[string]string{"package.json": "{}"}, "npm"},
		{map[string]string{"pyproject.toml": "[tool.poetry]\n"}, "poetry"},
		{map[string]string{"pyproject.toml": "[project]\n", "requirements.txt": ""}, "pip"},
		{map[string]string{"poetry.lock": "", "Pipfile": ""}, "pip"},
		{map[string]string{"Cargo.toml": ""}, "cargo"},
		{map[string]string{"go.mod": ""}, "go"},
		{map[string]string{"README.md": ""}, ""},
	} {
		dir := t.TempDir()
		for n, b := range tc.files {
			if err := os.WriteFile(filepath.Join(dir, n), []byte(b), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if got := depProjectType(dir); got != tc.want {
			t.Errorf("%v: %q, want %q", tc.files, got, tc.want)
		}
	}
	if installCommand("") != nil || len(installCommand("pip")) != 4 {
		t.Error("installCommand")
	}
}

// A base branch may be the project's own HEAD, a branch only on this
// computer, or one the remote has (Discord: humorce).
func TestFetchAndGetLatestRefBase(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	origin, repo := filepath.Join(dir, "origin.git"), filepath.Join(dir, "repo")
	sh := func(cwd string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = cwd
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	sh(dir, "init", "-q", "--bare", "-b", "main", origin)
	sh(dir, "init", "-q", "-b", "main", repo)
	sh(repo, "commit", "-q", "--allow-empty", "-m", "a")
	sh(repo, "remote", "add", "origin", origin)
	sh(repo, "push", "-q", "origin", "main", "main:develop")
	sh(repo, "branch", "local-only")
	g := &git{cwd: repo}
	for base, want := range map[string]string{
		"":           "origin/main",
		"HEAD":       "",
		" head ":     "",
		"develop":    "origin/develop",
		"local-only": "local-only",
		"nowhere":    "origin/nowhere",
	} {
		if got := g.fetchAndGetLatestRef(base); got != want {
			t.Errorf("fetchAndGetLatestRef(%q) = %q, want %q", base, got, want)
		}
	}
}
