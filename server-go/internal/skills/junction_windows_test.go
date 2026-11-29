package skills

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// A skill linked in with mklink /J (Magpie's skill link on Windows, which
// needs no admin rights) is ModeIrregular to Go, not ModeSymlink; the scan
// must follow it as Node's readdir does. Reported by sukkk on Discord.
func TestScanFollowsJunction(t *testing.T) {
	root := t.TempDir()
	real := filepath.Join(root, "store", "oil-ui")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	md := "---\nname: oil-ui\ndescription: d\n---\nbody\n"
	if err := os.WriteFile(filepath.Join(real, "SKILL.md"), []byte(md), 0o644); err != nil {
		t.Fatal(err)
	}
	skills := filepath.Join(root, "skills")
	if err := os.MkdirAll(skills, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", filepath.Join(skills, "oil-ui"), real).CombinedOutput(); err != nil {
		t.Fatalf("mklink /J: %v %s", err, out)
	}
	got := scanDir(skills, "agents")
	if len(got) != 1 {
		t.Fatalf("scan found %d skills through the junction, want 1", len(got))
	}
}
