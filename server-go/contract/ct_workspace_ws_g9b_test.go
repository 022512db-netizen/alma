//go:build contract

package contract

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// G9b: /ws/workspace/:id, the workspace file-tree watcher, frame for frame.
// Each step makes one kind of change, waits for its file_change frame and
// then for the debounced file_tree_sync, and records every raw frame in
// between: the ignore rules (dot paths, node_modules and the other build
// folders send nothing), the per-path debounce (three writes, one frame),
// the stat classification (add / addDir / change / unlink), the 1s tree
// debounce and the flood's one coarse `path:""` change. Only ISO
// timestamps (the frames' and the tree's modifiedAt) are replaced.
//
// Changes stay at the root or in a folder the watcher already holds, so
// the frames are the same on every platform's watcher; a file is added by
// renaming it in, so its creation is one event, not a create and a write.

var g9bISO = regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z`)

// g9bModified: a write to a file that is already there is "change" on
// Linux and Windows, but macOS's FSEvents still carries the created flag of
// a file made shortly before, and Node then reports "add". The test records
// both as one word; which one each platform sends is the watcher's own
// unit test.
var g9bModified = regexp.MustCompile(`"eventType":"(?:add|change)","path":"(seen\.txt|sub/inner\.txt)"`)

func g9bNorm(raw string) string {
	raw = g9bModified.ReplaceAllString(raw, `"eventType":"<add|change>","path":"$1"`)
	return g9bISO.ReplaceAllString(raw, "<ISO>")
}

func g9bWrite(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCtWorkspaceWsG9b(t *testing.T) {
	c := newClient(t)
	rec := &b32Rec{}

	// route: WS /ws/workspace/:rest
	u := wsDial(t, "/ws/workspace/ct-g9b-none")
	code, reason := wsaClosed(t, u, 5*time.Second)
	rec.line("unknown: %s, closed %d %q", strings.Join(u.rawSince(0), " "), code, reason)

	ws, dir := wsaWorkspace(t, c)
	outside := t.TempDir()
	for name, body := range map[string]string{
		"seen.txt": "seen", "Alpha.md": "alpha!", "zeta.txt": "z", "gone.txt": "bye",
		"sub/inner.txt": "inner", "sub/deep/leaf.json": "{}", ".hidden-ct": "h",
		"node_modules/dep.js": "x", "outputs/kept.txt": "kept",
	} {
		g9bWrite(t, filepath.Join(dir, filepath.FromSlash(name)), body)
	}
	id := esc(str(ws["id"]))

	a := wsDial(t, "/ws/workspace/"+id)
	a.waitFor(0, 15*time.Second, "initial tree", isType("file_tree_sync"))
	rec.line("initial: %s", g9bNorm(g9bFirst(a, 0, "file_tree_sync")))

	change := func(typ, p string) func(map[string]any) bool {
		return func(m map[string]any) bool {
			if m["type"] != "file_change" || m["path"] != p {
				return false
			}
			if typ == "modified" {
				return m["eventType"] == "change" || m["eventType"] == "add"
			}
			return m["eventType"] == typ
		}
	}
	renameIn := func(name string) {
		src := filepath.Join(outside, name)
		g9bWrite(t, src, "in:"+name)
		if err := os.Rename(src, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	// settle waits for the change last accepts and then for the tree that
	// follows it, and returns their indexes.
	settle := func(w *ctWS, mark int, label string, last func(map[string]any) bool) (int, int, time.Duration) {
		t.Helper()
		w.waitFor(mark, 20*time.Second, label+" change", last)
		ci := g9bIndex(w, mark, last)
		at := time.Now()
		w.waitFor(ci+1, 20*time.Second, label+" tree", isType("file_tree_sync"))
		return ci, g9bIndex(w, ci+1, isType("file_tree_sync")), time.Since(at)
	}

	// macOS's FSEvents may still hand over the files made above, which
	// Node then sends; a sentinel's change and tree go past all of them.
	mark := a.mark()
	renameIn("sentinel.txt")
	_, ti, _ := settle(a, mark, "sentinel", change("add", "sentinel.txt"))

	mark = ti + 1
	a.send(map[string]any{"type": "set_show_hidden_files", "showHiddenFiles": true})
	a.waitFor(mark, 15*time.Second, "tree with hidden files", isType("file_tree_sync"))
	rec.line("hidden on: %s", g9bNorm(g9bFirst(a, mark, "file_tree_sync")))
	mark = a.mark()
	a.send(map[string]any{"type": "set_show_hidden_files", "showHiddenFiles": "yes"})
	a.waitFor(mark, 15*time.Second, "tree without hidden files", isType("file_tree_sync"))
	off := g9bNorm(g9bFirst(a, mark, "file_tree_sync"))
	rec.line("hidden \"yes\": %s", off)
	if err := a.conn.Write(t.Context(), websocket.MessageText, []byte("not json")); err != nil {
		t.Fatal(err)
	}
	a.send(map[string]any{"type": "ct_other"})

	// step makes a change, waits for the file_change last accepts, then
	// for the tree after it, and records the frames from the change on.
	step := func(label string, act func(), last func(map[string]any) bool, raw bool) {
		t.Helper()
		mark := a.mark()
		act()
		ci, ti, gap := settle(a, mark, label, last)
		a.synced()
		raws, msgs := a.rawSince(mark), a.since(mark)
		changes, perPath := 0, 0
		for i := 0; i <= ti-mark; i++ {
			m := msgs[i]
			if m["type"] == "file_change" {
				changes++
				if m["path"] != "" {
					perPath++
				}
			}
			switch {
			case m["type"] == "file_tree_sync" && mark+i != ti:
				rec.line("%s: an extra tree before the change's", label)
			case m["type"] == "file_tree_sync" && !raw:
				rec.line("%s: tree has %d top-level entries", label, len(m["files"].([]any)))
			case raw || m["path"] == "":
				rec.line("%s: %s", label, g9bNorm(raws[i]))
			}
		}
		if !raw {
			rec.line("%s: %d file_change frames, %d of them for one path", label, changes, perPath)
		}
		rec.line("%s: change at %d of %d, tree came >=0.9s after it: %v", label, ci-mark, ti-mark, gap >= 900*time.Millisecond)
	}

	// Ignored paths first, then one that is not: only that one is sent.
	step("add", func() {
		g9bWrite(t, filepath.Join(dir, "node_modules", "dep.js"), "changed")
		g9bWrite(t, filepath.Join(dir, ".hidden-ct"), "changed")
		g9bWrite(t, filepath.Join(dir, ".cache-ct", "x.txt"), "x")
		g9bWrite(t, filepath.Join(dir, "build", "out.txt"), "x")
		renameIn("added.txt")
	}, change("add", "added.txt"), true)
	step("modify x3", func() {
		for i := range 3 {
			g9bWrite(t, filepath.Join(dir, "seen.txt"), fmt.Sprintf("seen %d", i))
		}
	}, change("modified", "seen.txt"), true)
	step("modify nested", func() {
		g9bWrite(t, filepath.Join(dir, "sub", "inner.txt"), "inner, changed")
	}, change("modified", "sub/inner.txt"), true)
	step("mkdir", func() {
		if err := os.Mkdir(filepath.Join(dir, "newdir"), 0o755); err != nil {
			t.Fatal(err)
		}
	}, change("addDir", "newdir"), true)
	step("delete", func() {
		if err := os.Remove(filepath.Join(dir, "gone.txt")); err != nil {
			t.Fatal(err)
		}
	}, change("unlink", "gone.txt"), true)
	step("outputs", func() {
		renameIn("outputs-new.txt")
	}, change("add", "outputs-new.txt"), true)

	// A second client gets the same frames.
	b := wsDial(t, "/ws/workspace/"+id)
	b.waitFor(0, 15*time.Second, "b's tree", isType("file_tree_sync"))
	mb := b.mark()
	step("two clients", func() { renameIn("both.txt") }, change("add", "both.txt"), true)
	_, bt, _ := settle(b, mb, "b", change("add", "both.txt"))
	for _, raw := range b.rawSince(mb)[:bt-mb+1] {
		rec.line("two clients, b: %s", g9bNorm(raw))
	}
	b.conn.Close(1000, "")
	step("after b left", func() { renameIn("after-b.txt") }, change("add", "after-b.txt"), true)

	// A flood: past 500 pending paths, one coarse change once it settles.
	step("flood", func() {
		for i := range 1200 {
			g9bWrite(t, filepath.Join(dir, "newdir", fmt.Sprintf("f%04d.txt", i)), "")
		}
	}, change("change", ""), false)
	goldenCompare(t, "workspace_ws_g9b.golden", rec.lines)
}

// g9bFirst is the first raw frame of type typ after mark.
func g9bFirst(w *ctWS, mark int, typ string) string {
	raws := w.rawSince(mark)
	for i, m := range w.since(mark) {
		if m["type"] == typ && i < len(raws) {
			return raws[i]
		}
	}
	return ""
}

// g9bIndex is the index of the first message after mark that pred accepts.
func g9bIndex(w *ctWS, mark int, pred func(map[string]any) bool) int {
	for i, m := range w.since(mark) {
		if pred(m) {
			return mark + i
		}
	}
	w.t.Fatalf("no such message after %d", mark)
	return -1
}
