package snapshots

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestPruneRetention(t *testing.T) {
	root := t.TempDir()
	s := Get(root)
	s.prune.last.Store(time.Now().Add(time.Hour).UnixNano()) // no background prune
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var ids []string
	for _, body := range []string{"one", "two", "three", "four"} {
		write("a.txt", body)
		write("keep.txt", "same")
		snap, err := s.Create("turn")
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, snap.ID)
	}
	// The first two are 40 days old; every object is past the grace.
	now := time.Now()
	h, _ := s.readHistory().([]any)
	for i, e := range h[:2] {
		e.(*jsonx.Object).Set("timestamp", now.Add(-time.Duration(40+i)*24*time.Hour).UTC().Format("2006-01-02T15:04:05.000Z"))
	}
	if err := os.WriteFile(s.history, jsonx.MarshalIndent(h, "  "), 0o644); err != nil {
		t.Fatal(err)
	}
	old := now.Add(-2 * time.Hour)
	for hash := range s.objectsOnDisk() {
		_ = os.Chtimes(s.objectPath(hash), old, old)
	}
	objectOf := func(body string) string {
		for hash := range s.objectsOnDisk() {
			if b, ok := s.readObject(hash); ok && string(b) == body {
				return hash
			}
		}
		return ""
	}
	one, two, three, same := objectOf("one"), objectOf("two"), objectOf("three"), objectOf("same")
	if one == "" || two == "" || three == "" || same == "" {
		t.Fatal("objects missing")
	}

	n, freed, err := s.Prune(now)
	if err != nil || n != 2 || freed <= 0 {
		t.Fatalf("prune = %d, %d, %v", n, freed, err)
	}
	for _, id := range ids[:2] {
		if _, err := os.Stat(s.manifestPath(id)); err == nil {
			t.Fatalf("%s kept", id)
		}
	}
	objs := s.objectsOnDisk()
	if _, ok := objs[one]; ok {
		t.Fatal("an object only old snapshots used was kept")
	}
	for _, x := range []string{three, same} {
		if _, ok := objs[x]; !ok {
			t.Fatal("an object a kept snapshot uses was deleted")
		}
	}
	if got := len(s.historyEntries()); got != 2 {
		t.Fatalf("history has %d", got)
	}

	// Over the size limit, only the newest stays.
	cfg := jsonx.NewObject()
	cfg.Set("maxSizeMB", 0.000001)
	cfg.Set("retentionDays", float64(0))
	if err := os.WriteFile(s.config, jsonx.Marshal(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	if n, _, err := s.Prune(now); err != nil || n != 1 {
		t.Fatalf("size prune = %d, %v", n, err)
	}
	if hs := s.historyEntries(); len(hs) != 1 || hs[0].id != ids[3] {
		t.Fatalf("history after size prune: %+v", hs)
	}
	if _, ok := s.objectsOnDisk()[three]; ok {
		t.Fatal("three kept")
	}
	if _, ok := s.objectsOnDisk()[same]; !ok {
		t.Fatal("the newest snapshot lost an object")
	}
	// Nothing to do: nothing changes.
	if n, _, _ := s.Prune(now); n != 0 {
		t.Fatalf("second prune deleted %d", n)
	}
}
