package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Tests read the stores' files back right after a set, and set the maps to
// nil as a restart would: they write at once.
func init() { localWriteDelay = 0 }

// lsDelayed gives a test stores of its own and the app's deferred writes.
func lsDelayed(t testing.TB, delay time.Duration) (prefs, local string) {
	t.Helper()
	dir := t.TempDir()
	prefs, local = filepath.Join(dir, "ui-prefs.json"), filepath.Join(dir, "native-local-storage.json")
	t.Setenv("ALMA_NATIVE_PREFS", prefs)
	was := cvLocalPath
	cvLocalPath = func() string { return local }
	LocalFlush()
	localWriteDelay = delay
	t.Cleanup(func() {
		LocalFlush()
		localWriteDelay = 0
		cvLocalPath = was
	})
	return prefs, local
}

func lsFile(t *testing.T, p string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("%s: %v in %q", p, err, b)
	}
	return m
}

// A draft is saved with every letter typed: none of them writes the file,
// one write after them has the last, and quitting has it at once.
func TestLocalStoreWritesOnceForMany(t *testing.T) {
	prefs, local := lsDelayed(t, time.Hour)
	for i := range 50 {
		artPrefSet("draft", strings.Repeat("a", i+1))
		cvLocalSet("draft", strings.Repeat("b", i+1))
	}
	artPrefSet("gone", 1)
	artPrefDel("gone")
	cvLocalSet("gone", "1")
	cvLocalDel("gone")
	if lsFile(t, prefs) != nil || lsFile(t, local) != nil {
		t.Fatal("a set wrote the file itself")
	}
	var s string
	if artPrefGet("draft", &s); len(s) != 50 {
		t.Fatalf("reads %d letters back, want 50", len(s))
	}
	LocalFlush()
	m, l := lsFile(t, prefs), lsFile(t, local)
	if m["draft"] != strings.Repeat("a", 50) || l["draft"] != strings.Repeat("b", 50) {
		t.Fatalf("files hold %v and %v", m, l)
	}
	if _, ok := m["gone"]; ok {
		t.Fatal("a deleted pref is in the file")
	}
	if _, ok := l["gone"]; ok {
		t.Fatal("a deleted key is in the file")
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(prefs), "*.tmp")); len(left) > 0 {
		t.Fatalf("left behind %v", left)
	}
}

// Without a flush the file follows by itself.
func TestLocalStoreWritesByItself(t *testing.T) {
	prefs, _ := lsDelayed(t, 20*time.Millisecond)
	artPrefSet("k", "one")
	artPrefSet("k", "two")
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if lsFile(t, prefs)["k"] == "two" {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("the file holds %v", lsFile(t, prefs))
		}
	}
}

// A slow disk holds up no reader and no writer of the stores.
func TestLocalStoreDoesNotWaitForTheDisk(t *testing.T) {
	prefs, _ := lsDelayed(t, time.Hour)
	stuck, free := make(chan bool), make(chan bool)
	localFiles.later(filepath.Join(filepath.Dir(prefs), "slow.json"), func() []byte {
		close(stuck)
		<-free
		return []byte("{}")
	})
	flushed := make(chan bool)
	go func() { LocalFlush(); close(flushed) }()
	<-stuck
	done := make(chan bool)
	go func() {
		defer close(done)
		artPrefSet("k", 1)
		cvLocalSet("k", "1")
		var n int
		artPrefGet("k", &n)
		cvLocalGet("k")
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Error("a set or a get waited for a file being written")
	}
	close(free)
	<-flushed
	LocalFlush()
	if lsFile(t, prefs)["k"] != 1.0 {
		t.Fatal("what was set during the write was lost")
	}
}

// BenchmarkLocalStoreSet is what a letter typed to an agent costs the UI
// thread for its draft, with Alma's own keys and with the 3495 keys, 3.8 MB,
// an import from Electron left on a real computer (postmortem 434).
func BenchmarkLocalStoreSet(b *testing.B) {
	for _, n := range []int{30, 3495} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			lsDelayed(b, 300*time.Millisecond)
			for i := range n {
				artPrefSet(fmt.Sprint("key-", i), strings.Repeat(`a "b" 1 `, 110))
			}
			LocalFlush()
			b.ReportAllocs()
			for i := 0; b.Loop(); i++ {
				artPrefSet("alma.herdr.draft.x", "typed "+fmt.Sprint(i))
				var s string
				artPrefGet("alma.herdr.draft.x", &s)
			}
		})
	}
}
