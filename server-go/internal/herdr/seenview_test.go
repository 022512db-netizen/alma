package herdr

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// writeView writes a view.json like Herdr.app's at HQ's scale (about
// 100 KB: a thousand tabs, 485 attention entries), seen for every pane
// whose index is a multiple of mod.
func writeView(tb testing.TB, file string, mod int) {
	tb.Helper()
	var b strings.Builder
	b.WriteString(`{"active":"sp0","spaces":{"sp0":"tb0"},"tabs":{`)
	for i := 0; i < 1000; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `"adopt:tb:t%d":{"focused":"adopt:p:t%d","before":[],"zoomed":null,"settled":null}`, i, i)
	}
	b.WriteString(`},"recent":[],"attention":{`)
	for i := 0; i < 485; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `"t%d":{"word":null,"seen":%v}`, i, i%mod == 0)
	}
	b.WriteString(`}}`)
	if err := os.WriteFile(file, []byte(b.String()), 0o644); err != nil {
		tb.Fatal(err)
	}
}

func viewSource(tb testing.TB) (*CoreSource, string) {
	dir := tb.TempDir()
	s := NewCoreSource(nil, CoreSourceOptions{AppSocket: filepath.Join(dir, "herdr-app.sock")})
	return s, filepath.Join(dir, "view.json")
}

// TestSeenRereadsAChangedView: seen() answers from its last read only
// while view.json is unchanged and was not written just now.
func TestSeenRereadsAChangedView(t *testing.T) {
	s, file := viewSource(t)
	if at, terms := s.seen(); at != 0 || len(terms) != 0 {
		t.Fatalf("no view: %v %v", at, terms)
	}
	writeView(t, file, 2)
	old := time.Now().Add(-time.Minute)
	os.Chtimes(file, old, old)
	fi, _ := os.Stat(file)
	at, terms := s.seen()
	if at != mtimeOf(fi) || len(terms) != 243 || !terms["t0"] || terms["t1"] {
		t.Fatalf("first read: %v %d", at, len(terms))
	}
	if _, again := s.seen(); fmt.Sprintf("%p", again) != fmt.Sprintf("%p", terms) {
		t.Fatal("an unchanged view was read again")
	}
	// A view written just now is read again, whatever its stat says.
	writeView(t, file, 3)
	now := time.Now()
	os.Chtimes(file, now, now)
	if _, terms := s.seen(); len(terms) != 162 || !terms["t3"] || terms["t2"] {
		t.Fatalf("changed view: %d", len(terms))
	}
	writeView(t, file, 5)
	os.Chtimes(file, old, old)
	if _, terms := s.seen(); len(terms) != 97 || !terms["t5"] {
		t.Fatalf("view written back to an old mtime: %d", len(terms))
	}
	os.Remove(file)
	if at, terms := s.seen(); at != 0 || len(terms) != 0 {
		t.Fatalf("view gone: %v %v", at, terms)
	}
}

// BenchmarkSeenView is one read's view.json, unchanged since the last.
func BenchmarkSeenView(b *testing.B) {
	s, file := viewSource(b)
	writeView(b, file, 2)
	old := time.Now().Add(-time.Minute)
	os.Chtimes(file, old, old)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, terms := s.seen(); len(terms) != 243 {
			b.Fatal(len(terms))
		}
	}
}
