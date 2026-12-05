//go:build contract

package contract

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// TestCtRollbackBigWorkspace: "Rollback to this message" in a real-sized
// project (X: @LinChristi58144: both rollback choices failed, every time).
// The rollback copied every file of the workspace to a backup and wrote
// every file of the snapshot back, and Go's bridge call to Node for it
// had a 10s deadline: past it Go sent the route to Node, which ran the
// whole rollback a second time while the first was still going, and the
// desktop gave up after its one-minute client timeout. Now only the files
// that differ from the snapshot are backed up, written or deleted, and
// the bridge call waits for Node's answer.
func TestCtRollbackBigWorkspace(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")
	dir := filepath.Join(ctTempDir(t), "bigws")
	const files = 30000
	for i := 0; i < files; i++ {
		p := filepath.Join(dir, "src", fmt.Sprintf("d%03d", i/100), fmt.Sprintf("f%05d.txt", i))
		if i%100 == 0 {
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(p, []byte(strings.Repeat(fmt.Sprintf("line %d\n", i), 200)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ctWriteFile(t, dir, "a.txt", "original\n")
	untouched := filepath.Join(dir, "src", "d123", "f12345.txt")
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(untouched, old, old); err != nil {
		t.Fatal(err)
	}

	wsp := ctWorkspace(t, c, dir)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	llm.On(tfStream("ct-rb-big"), mockllm.Reply{Text: "big reply"})
	rid := str(ctThread(t, c, map[string]any{"model": model, "workspaceId": str(wsp["id"])})["id"])
	u, _, _ := tfTurn(t, ws, rid, model, "ct-rb-big")
	tfIdle(t, c, rid)
	deadline := time.Now().Add(2 * time.Minute)
	for {
		m := c.get("/api/threads/" + esc(rid)).Want(200).Obj()
		if snapOf(m, u) != "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no snapshot on %s", u)
		}
		time.Sleep(200 * time.Millisecond)
	}

	ctWriteFile(t, dir, "a.txt", "changed\n")
	ctWriteFile(t, dir, "b.txt", "new\n")
	start := time.Now()
	res := c.post("/api/messages/"+esc(u)+"/rollback", map[string]any{"mode": "files-only"}).Want(200).Obj()
	t.Logf("rollback of %d files: %v", files, time.Since(start))
	if res["success"] != true {
		t.Fatalf("rollback = %v", res)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(b) != "original\n" {
		t.Fatalf("a.txt after rollback = %q", b)
	}
	if _, err := os.Stat(filepath.Join(dir, "b.txt")); !os.IsNotExist(err) {
		t.Fatalf("b.txt survived the rollback: %v", err)
	}
	if rf, _ := res["restoredFiles"].([]any); len(rf) != files+1 {
		t.Fatalf("restoredFiles: %d, want %d", len(rf), files+1)
	}
	// A file the rollback had nothing to do for is left as it was.
	if st, err := os.Stat(untouched); err != nil || !st.ModTime().Equal(old) {
		t.Fatalf("%s was rewritten: %v %v", untouched, st.ModTime(), err)
	}
	// The backup holds what the rollback replaced or deleted, nothing else.
	bp, _ := res["backupPath"].(string)
	var backed []string
	_ = filepath.WalkDir(bp, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(bp, p)
			backed = append(backed, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(backed)
	if strings.Join(backed, ",") != "a.txt,b.txt" {
		t.Fatalf("backup %s holds %d files: %.200v", bp, len(backed), backed)
	}
	if b, _ := os.ReadFile(filepath.Join(bp, "a.txt")); string(b) != "changed\n" {
		t.Fatalf("backup a.txt = %q", b)
	}
}

// snapOf is the snapshotId on message id in a GET /api/threads/:id answer.
func snapOf(thread map[string]any, id string) string {
	msgs, _ := thread["messages"].([]any)
	for _, m := range msgs {
		mm, _ := m.(map[string]any)
		if mm["id"] != id {
			continue
		}
		meta, _ := mm["metadata"].(map[string]any)
		s, _ := meta["snapshotId"].(string)
		return s
	}
	return ""
}
