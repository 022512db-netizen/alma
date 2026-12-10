package snapshots

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func walkRel(t *testing.T, base string) []string {
	t.Helper()
	var out []string
	filepath.Walk(base, func(p string, info os.FileInfo, err error) error { //nolint:errcheck
		if err == nil && !info.IsDir() {
			rel, _ := filepath.Rel(base, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(out)
	return out
}

// G232: snapshotService.rollback.test.ts's case, on a Service that did
// not make the snapshot (as after a restart, or a Node-made snapshot).
func TestG232Rollback(t *testing.T) {
	root := t.TempDir()
	for i := range 50 {
		write(t, root, filepath.Join("src", "f"+jsonx.FormatNumber(float64(i))+".txt"), "file")
	}
	write(t, root, "a.txt", "original")
	write(t, root, "gone.txt", "deleted after the snapshot")
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	untouched := filepath.Join(root, "src", "f7.txt")
	if err := os.Chtimes(untouched, old, old); err != nil {
		t.Fatal(err)
	}
	snap, err := Get(root).Create("before")
	if err != nil {
		t.Fatal(err)
	}
	write(t, root, "a.txt", "changed")
	write(t, root, "b.txt", "new")
	if err := os.Remove(filepath.Join(root, "gone.txt")); err != nil {
		t.Fatal(err)
	}

	regMu.Lock()
	delete(registry, root)
	regMu.Unlock()
	s := Get(root)
	res, err := s.Rollback(snap.ID)
	if err != nil {
		t.Fatal(err)
	}
	if res.Val("success") != true {
		t.Fatalf("result %s", jsonx.Marshal(res))
	}
	idx, _ := jsonx.AsObject(readJSON(t, filepath.Join(root, ".alma-snapshots", "snapshots", snap.ID+".json")).(*jsonx.Object).Val("index"))
	var restored []string
	for _, v := range res.Val("restoredFiles").([]any) {
		restored = append(restored, v.(string))
	}
	sort.Strings(restored)
	want := idx.Keys()
	sort.Strings(want)
	if strings.Join(restored, ",") != strings.Join(want, ",") {
		t.Fatalf("restored %v, want %v", restored, want)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "a.txt")); string(b) != "original" {
		t.Fatalf("a.txt %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "gone.txt")); string(b) != "deleted after the snapshot" {
		t.Fatalf("gone.txt %q", b)
	}
	if _, err := os.Stat(filepath.Join(root, "b.txt")); !os.IsNotExist(err) {
		t.Fatalf("b.txt kept: %v", err)
	}
	if st, _ := os.Stat(untouched); !st.ModTime().Equal(old) {
		t.Fatalf("untouched file written: %v", st.ModTime())
	}
	backup, _ := res.Val("backupPath").(string)
	if !strings.HasPrefix(backup, filepath.Join(root, ".alma-snapshots", "backups", "backup-")) {
		t.Fatalf("backup %q", backup)
	}
	if got := walkRel(t, backup); strings.Join(got, ",") != "a.txt,b.txt" {
		t.Fatalf("backup holds %v", got)
	}
	if b, _ := os.ReadFile(filepath.Join(backup, "a.txt")); string(b) != "changed" {
		t.Fatalf("backup a.txt %q", b)
	}
	// The current index is the snapshot's: the next snapshot sees b.txt
	// gone as nothing changed.
	cur, _ := jsonx.AsObject(readJSON(t, filepath.Join(root, ".alma-snapshots", "index.json")))
	if string(jsonx.Marshal(cur)) != string(jsonx.Marshal(idx)) {
		t.Fatalf("index %s", jsonx.Marshal(cur))
	}
	next, err := s.Create("after")
	if err != nil || next.Added+next.Modified+next.Deleted != 0 {
		t.Fatalf("after rollback: %+v %v", next, err)
	}
}

func TestG232RollbackEdges(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.txt", "x")
	s := Get(root)
	snap, err := s.Create("one")
	if err != nil {
		t.Fatal(err)
	}

	res, err := s.Rollback("nope")
	if err != nil || res.Val("success") != false || res.Val("error") != "Snapshot nope not found" {
		t.Fatalf("missing: %v %v", res, err)
	}
	if _, err := os.Stat(filepath.Join(root, ".alma-snapshots", "backups")); !os.IsNotExist(err) {
		t.Fatal("a backup made for a missing snapshot")
	}

	// An index Go might read differently is Node's (nothing touched).
	snapDir := filepath.Join(root, ".alma-snapshots", "snapshots")
	for name, body := range map[string]string{
		"short": `{"index":{"a.txt":"ab"}}`,
		"proto": `{"index":{"constructor":"` + strings.Repeat("a", 64) + `"}}`,
		"noidx": `{"id":"x"}`,
		"num":   `7`,
	} {
		if err := os.WriteFile(filepath.Join(snapDir, name+".json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Rollback(name); err != ErrRollbackNode {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if err := os.WriteFile(filepath.Join(snapDir, "null.json"), []byte(`null`), 0o644); err != nil {
		t.Fatal(err)
	}
	if res, err := s.Rollback("null"); err != nil || res.Val("error") != "Snapshot null not found" {
		t.Fatalf("null: %v %v", res, err)
	}
	write(t, root, "toString", "a root file Node never deletes")
	if _, err := s.Rollback(snap.ID); err != ErrRollbackNode {
		t.Fatalf("proto file: %v", err)
	}
	os.Remove(filepath.Join(root, "toString")) //nolint:errcheck

	// Too large: Node's SnapshotTooLargeError message, nothing touched.
	defer func(n int) { MaxSnapshotFiles = n }(MaxSnapshotFiles)
	write(t, root, "b.txt", "y")
	MaxSnapshotFiles = 1
	res, err = s.Rollback(snap.ID)
	if err != nil || res.Val("error") != (&TooLargeError{root}).Error() {
		t.Fatalf("too large: %v %v", res, err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "b.txt")); string(b) != "y" {
		t.Fatal("too large touched b.txt")
	}
}
