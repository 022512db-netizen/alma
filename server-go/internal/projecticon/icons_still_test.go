package projecticon

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// A checkout whose files are as they were isn't searched again every ten
// minutes; one git added to is.
func TestIconsStill(t *testing.T) {
	env := gitEnv(t)
	root, _ := filepath.EvalSymlinks(t.TempDir())
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir, cmd.Env = root, env
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
	}
	git("init", "-q")
	sub := filepath.Join(root, "src")
	os.Mkdir(sub, 0o755)
	os.WriteFile(filepath.Join(root, "a.txt"), nil, 0o644)
	git("add", ".")
	now, looked := time.Now(), 0
	icons := &Icons{
		Now:     func() time.Time { return now },
		Find:    func(string, Files) *Icon { looked++; return &Icon{PNG: []byte("A")} },
		FilesOn: func(string) Files { return Local{Env: env, Home: func() string { return "/nowhere" }} },
	}
	ask := func(step string, want int) {
		t.Helper()
		looked = 0
		if out := icons.ForPanes([]PaneSpace{{Workspace: "w", Cwd: sub}}); len(out) != 1 || looked != want {
			t.Fatalf("%s: %v, looked %d times", step, out, looked)
		}
	}
	ask("first", 1)
	now = now.Add(keep)
	ask("still", 0)
	now = now.Add(keep)
	os.WriteFile(filepath.Join(sub, "logo.png"), []byte("png"), 0o644)
	git("add", ".")
	ask("a logo came", 1)
	ask("just now", 0)
	now = now.Add(keepStill)
	ask("long after", 1)

	if (Local{}).RootStands(sub, filepath.Dir(root)) || !(Local{}).RootStands(sub, root) {
		t.Fatal("RootStands")
	}
	os.Mkdir(filepath.Join(sub, ".git"), 0o755)
	if (Local{}).RootStands(sub, root) {
		t.Fatal("a repository within")
	}
}
