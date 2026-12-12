package herdr

import (
	"os"
	"path/filepath"
	"testing"
)

// An agy pane lists Antigravity's skills and workflows: the project's
// customization folders up to the repository's top, ~/.gemini/config and
// ~/.agents/skills; the project's wins a name (yetone/alma-releases#956).
func TestAgyListsSkills(t *testing.T) {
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
	write(filepath.Join(repo, ".agents", "skills", "deploy", "SKILL.md"), "---\nname: deploy\ndescription: The project's deploy\n---\n")
	write(filepath.Join(repo, "pkg", "_agents", "skills", "nested", "SKILL.md"), "---\ndescription: Nested\n---\n")
	write(filepath.Join(repo, ".agent", "workflows", "release.md"), "---\ndescription: Release steps\n---\n")
	write(filepath.Join(home, ".gemini", "config", "skills", "deploy", "SKILL.md"), "---\nname: deploy\ndescription: Global deploy\n---\n")
	write(filepath.Join(home, ".gemini", "config", "skills", "triage", "SKILL.md"), "---\ndescription: Triage\n---\n")
	write(filepath.Join(home, ".gemini", "config", "global_workflows", "standup.md"), "---\ndescription: Standup\n---\n")
	write(filepath.Join(home, ".agents", "skills", "shared", "SKILL.md"), "---\ndescription: Shared\n---\n")
	write(filepath.Join(base, "outside", ".agents", "skills", "beyond", "SKILL.md"), "---\ndescription: Beyond the repo\n---\n")

	list, ok := listAgentCommands("agy", commandRoots{home: home, cwd: filepath.Join(repo, "pkg")})
	if !ok {
		t.Fatal("not answered")
	}
	got := map[string]agentCommand{}
	for _, c := range list {
		got[c.name] = c
	}
	for n, want := range map[string]string{"deploy": "skill", "nested": "skill", "release": "command", "triage": "skill", "standup": "command", "shared": "skill"} {
		if got[n].source != want {
			t.Fatalf("%s: %+v, want source %s; all %v", n, got[n], want, got)
		}
	}
	if d := got["deploy"].description; d != "The project's deploy" {
		t.Fatalf("deploy from the global folder won over the project's: %q", d)
	}
	if _, ok := got["beyond"]; ok {
		t.Fatalf("a skill above the repository's top listed: %v", got)
	}
}
