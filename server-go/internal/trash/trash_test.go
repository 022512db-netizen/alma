package trash

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCandidate(t *testing.T) {
	for _, c := range []struct {
		base string
		n    int
		dir  bool
		want string
	}{
		{"a", 1, true, "a"},
		{"a.b", 2, true, "a.b 2"},
		{"a.txt", 2, false, "a 2.txt"},
		{".env", 3, false, ".env 3"},
	} {
		if got := candidate(c.base, c.n, c.dir); got != c.want {
			t.Errorf("candidate(%q, %d, %v) = %q, want %q", c.base, c.n, c.dir, got, c.want)
		}
	}
}

// TestItem: a folder goes to the trash with its contents, a second one of
// the same name gets the next name, and a missing path errors.
func TestItem(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		if err := Item(t.TempDir()); err != ErrUnsupported {
			t.Fatalf("Item = %v, want ErrUnsupported", err)
		}
		return
	}
	home := t.TempDir()
	t.Setenv("XDG_DATA_HOME", "")
	old := Home
	Home = func() (string, error) { return home, nil }
	t.Cleanup(func() { Home = old })
	trashDir := filepath.Join(home, ".Trash")
	if runtime.GOOS == "linux" {
		trashDir = filepath.Join(home, ".local", "share", "Trash", "files")
	}
	src := filepath.Join(home, "work")
	for i := 0; i < 2; i++ {
		dir := filepath.Join(src, "chat")
		if err := os.MkdirAll(filepath.Join(dir, "outputs"), 0o755); err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(dir, "outputs", "a.txt"), []byte("x"), 0o644)
		if err := Item(dir); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatalf("%s still there: %v", dir, err)
		}
	}
	for _, name := range []string{"chat", "chat 2"} {
		if b, err := os.ReadFile(filepath.Join(trashDir, name, "outputs", "a.txt")); err != nil || string(b) != "x" {
			t.Fatalf("%s in the trash: %q %v", name, b, err)
		}
	}
	if runtime.GOOS == "linux" {
		b, err := os.ReadFile(filepath.Join(home, ".local", "share", "Trash", "info", "chat 2.trashinfo"))
		if err != nil || !strings.HasPrefix(string(b), "[Trash Info]\nPath="+filepath.Join(src, "chat")+"\nDeletionDate=") {
			t.Fatalf("trashinfo %q %v", b, err)
		}
	}
	if err := Item(filepath.Join(home, "nope")); err == nil {
		t.Fatal("a missing path went to the trash")
	}
}
