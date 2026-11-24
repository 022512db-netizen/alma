package workspaces

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func mpWrite(t *testing.T, root, rel, text string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mpRead(t *testing.T, root, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
	return string(b)
}

// TestMoveChatFolder: a session folder's files all move into the folder
// picked, merged, nothing overwritten; the empty scaffold stays out and the
// old folder becomes a link (Discord: Lifesign).
func TestMoveChatFolder(t *testing.T) {
	base := t.TempDir()
	src := filepath.Join(base, "2026-11-24", "pixel-garden")
	dst := filepath.Join(base, "Projects", "Garden")
	mpWrite(t, src, "outputs/report.md", "new report")
	mpWrite(t, src, "work/app/index.html", "<h1>hi</h1>")
	mpWrite(t, src, "notes.txt", "root file")
	mpWrite(t, src, ".alma/todos-t1.md", "- [ ] x")
	mpWrite(t, src, "site", "a file")
	if err := os.MkdirAll(filepath.Join(src, "tmp"), 0o755); err != nil {
		t.Fatal(err)
	}
	mpWrite(t, dst, "outputs/report.md", "the user's report")
	mpWrite(t, dst, "site/index.html", "x")

	res, err := moveChatFolder(src, dst, sessionScaffold)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.left) != 0 {
		t.Fatalf("left %v", res.left)
	}
	for rel, want := range map[string]string{
		"outputs/report.md":   "the user's report",
		"outputs/report 2.md": "new report",
		"work/app/index.html": "<h1>hi</h1>",
		"notes.txt":           "root file",
		".alma/todos-t1.md":   "- [ ] x",
		"site/index.html":     "x",
		"site 2":              "a file",
	} {
		if got := mpRead(t, dst, rel); got != want {
			t.Fatalf("%s = %q, want %q", rel, got, want)
		}
	}
	if _, err := os.Lstat(filepath.Join(dst, "tmp")); err == nil {
		t.Fatal("empty tmp/ carried over")
	}
	if runtime.GOOS != "windows" {
		if fi, err := os.Lstat(src); err != nil || fi.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("old folder not a link: %v", err)
		}
		if got := mpRead(t, src, "notes.txt"); got != "root file" {
			t.Fatal("old path does not open")
		}
	}
}

func TestFreeNameAndTarget(t *testing.T) {
	d := t.TempDir()
	mpWrite(t, d, "a.txt", "")
	mpWrite(t, d, "a 2.txt", "")
	mpWrite(t, d, ".env", "")
	mpWrite(t, d, "f", "")
	for name, want := range map[string]string{"a.txt": "a 3.txt", ".env": ".env 2", "b.txt": "b.txt"} {
		if got := filepath.Base(freeName(d, name)); got != want {
			t.Fatalf("freeName(%s) = %s, want %s", name, got, want)
		}
	}
	if chatFolderTargetError(d, filepath.Join(d, "outputs")) == "" {
		t.Fatal("a folder inside the chat folder taken")
	}
	if chatFolderTargetError(filepath.Join(d, "x"), filepath.Join(d, "f")) == "" {
		t.Fatal("a file taken")
	}
	if msg := chatFolderTargetError(filepath.Join(d, "x"), filepath.Join(d, "y")); msg != "" {
		t.Fatal(msg)
	}
}

// TestCopyAll: the cross-volume fallback copies folders, files and links.
func TestCopyAll(t *testing.T) {
	d := t.TempDir()
	src := filepath.Join(d, "s")
	mpWrite(t, src, "a/b.txt", "b")
	if runtime.GOOS != "windows" {
		if err := os.Symlink("a/b.txt", filepath.Join(src, "link")); err != nil {
			t.Fatal(err)
		}
	}
	if err := copyAll(src, filepath.Join(d, "t")); err != nil {
		t.Fatal(err)
	}
	if mpRead(t, filepath.Join(d, "t"), "a/b.txt") != "b" {
		t.Fatal("file not copied")
	}
	if runtime.GOOS != "windows" {
		if l, err := os.Readlink(filepath.Join(d, "t", "link")); err != nil || l != "a/b.txt" {
			t.Fatalf("link %q %v", l, err)
		}
	}
}

// TestMoveChatFolderToAncestor: a project picked above the chat's folder
// takes its files, but the emptied folder is not linked back (a loop).
func TestMoveChatFolderToAncestor(t *testing.T) {
	base := t.TempDir()
	src := filepath.Join(base, "2026-11-24", "pixel-garden")
	mpWrite(t, src, "notes.txt", "n")
	if _, err := moveChatFolder(src, base, sessionScaffold); err != nil {
		t.Fatal(err)
	}
	if mpRead(t, base, "notes.txt") != "n" {
		t.Fatal("not moved")
	}
	if fi, err := os.Lstat(src); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		t.Fatal("linked back from inside the project")
	}
}
