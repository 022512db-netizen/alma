package herdr

import (
	"os"
	"path/filepath"
	"testing"
)

// pi reads the shared .agents skills too: the project's and its parents' up
// to the repository's top, and ~/.agents/skills (Discord: earthchen).
func TestPiListsAgentsSkills(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	repo := filepath.Join(base, "outside", "repo")
	write := func(f, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(repo, ".git", "HEAD"), "ref: refs/heads/main\n")
	write(filepath.Join(home, ".pi", "agent", "skills", "own", "SKILL.md"), "---\ndescription: pi's own\n---\n")
	write(filepath.Join(home, ".agents", "skills", "shared", "SKILL.md"), "---\ndescription: Shared\n---\n")
	write(filepath.Join(repo, ".agents", "skills", "repo-top", "SKILL.md"), "---\ndescription: Repo\n---\n")
	write(filepath.Join(repo, "pkg", ".agents", "skills", "nested", "SKILL.md"), "---\ndescription: Nested\n---\n")
	write(filepath.Join(base, "outside", ".agents", "skills", "beyond", "SKILL.md"), "---\ndescription: Beyond the repo\n---\n")

	list, ok := listAgentCommands("pi", commandRoots{home: home, cwd: filepath.Join(repo, "pkg")})
	if !ok {
		t.Fatal("not answered")
	}
	got := map[string]string{}
	for _, c := range list {
		got[c.name] = c.description
	}
	for _, n := range []string{"skill:own", "skill:shared", "skill:repo-top", "skill:nested"} {
		if got[n] == "" {
			t.Fatalf("%s missing: %v", n, got)
		}
	}
	if _, ok := got["skill:beyond"]; ok {
		t.Fatalf("a skill above the repository's top listed: %v", got)
	}
}
