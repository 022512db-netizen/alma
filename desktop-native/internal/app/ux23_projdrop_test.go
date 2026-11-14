package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Several folders dropped on the project list are each added, a plain
// file among them passed over, and the toast names what was added.
func TestUx23ProjectDrop(t *testing.T) {
	a := New() // no client: the adds themselves go nowhere
	dir := t.TempDir()
	one, two := filepath.Join(dir, "orbit"), filepath.Join(dir, "comet")
	file := filepath.Join(dir, "notes.txt")
	os.Mkdir(one, 0o755)
	os.Mkdir(two, 0o755)
	os.WriteFile(file, nil, 0o644)

	a.w8AddProjectDirs([]string{file})
	if len(a.toasts) != 0 {
		t.Fatal("a plain file was taken for a project")
	}
	a.w8AddProjectDirs([]string{one, file, two + string(filepath.Separator)})
	if len(a.toasts) != 1 {
		t.Fatalf("%d toasts", len(a.toasts))
	}
	if s := a.toasts[0].title; !strings.Contains(s, "orbit, comet") || strings.Contains(s, "notes") {
		t.Fatalf("toast %q", s)
	}
}
