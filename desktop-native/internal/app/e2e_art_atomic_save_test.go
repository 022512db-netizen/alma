//go:build e2e

package app

// The open file survives saves that replace it (Discord: WSFcloud): a temp
// file renamed over it (what the AI's write and most editors do), and an
// editor's "safe write" that moves the old file aside first. The real
// server's watcher sees both; the view reloads and never says the file
// was moved or deleted. Shots: the Markdown preview with math before and
// after each save.

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestE2EArtAtomicSave(t *testing.T) {
	e := artE2ESetup(t, false)
	a, tt := e.a, e.tt
	s := a.artS()
	e.wait(t, "workspace bound", func() bool { return a.artReady() })
	x, y := artRailButtonAt(0)
	tt.ClickAt(x, y)
	tt.Move(300, 500)
	e.idle(800 * time.Millisecond)
	e.wait(t, "tree", func() bool { return s.files.loaded && len(s.files.tree) > 0 })

	const name = "proof.md"
	file := filepath.Join(e.ws, name)
	body := func(v string) string {
		return "# Proof (" + v + ")\n\n$$\nN = \\frac{1}{f} \\sum_{g\\notin\\Phi} \\sum_{\\chi\\in\\hat G} \\chi(g)\\, w(g)\n$$\n\nSaved as " + v + ".\n"
	}
	if err := os.WriteFile(file, []byte(body("v1")), 0o644); err != nil {
		t.Fatal(err)
	}
	e.wait(t, "file in tree", func() bool { return artFindNode(s.files.tree, name) != nil })
	a.artSelectFile(s, name)
	v := &s.files.view
	has := func(want string) func() bool {
		return func() bool { return v.content != nil && v.content.Content == want }
	}
	e.wait(t, "v1", has(body("v1")))
	e.idle(800 * time.Millisecond)
	shot(t, tt, "art-atomic-0-open")

	steady := func(what, want string) {
		t.Helper()
		e.wait(t, what, has(want))
		// Past the watcher's debounce, the recheck and the tree rebuild.
		for i := 0; i < 30; i++ {
			time.Sleep(100 * time.Millisecond) // real time: the watcher and the server
			e.idle(100 * time.Millisecond)
			if v.missing {
				t.Fatalf("%s: the view says the file is gone", what)
			}
		}
		if !has(want)() {
			t.Fatalf("%s: content went stale", what)
		}
	}

	// A temp file renamed over the path.
	tmp := filepath.Join(e.ws, "."+name+".tmp-123")
	if err := os.WriteFile(tmp, []byte(body("v2")), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, file); err != nil {
		t.Fatal(err)
	}
	steady("rename over", body("v2"))
	shot(t, tt, "art-atomic-1-rename")

	// "Safe write": the old file moved aside, the new one written, the
	// backup removed. The path is really gone for a moment.
	bak := file + "~"
	if err := os.Rename(file, bak); err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	if err := os.WriteFile(file, []byte(body("v3")), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(bak)
	steady("safe write", body("v3"))
	shot(t, tt, "art-atomic-2-safewrite")

	// Really deleted: missing.
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	e.wait(t, "missing once deleted", func() bool { return v.missing })
	e.idle(500 * time.Millisecond)
	shot(t, tt, "art-atomic-3-deleted")
}
