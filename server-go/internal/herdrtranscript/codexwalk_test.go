package herdrtranscript

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// codexTree writes a ~/.codex/sessions shaped like a heavy user's (HQ's:
// 149 day folders, ~18k rollouts, Jul–Dec), with fresh of them written
// in the last minutes and the rest on their day. It returns the home.
func codexTree(tb testing.TB, root string, days, perDay, fresh int) (string, time.Time) {
	tb.Helper()
	home := filepath.Join(root, "home")
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.Local)
	n := 0
	for d := 0; d < days; d++ {
		day := now.AddDate(0, 0, -d)
		dir := filepath.Join(home, ".codex", "sessions", strconv.Itoa(day.Year()), fmt.Sprintf("%02d", int(day.Month())), fmt.Sprintf("%02d", day.Day()))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			tb.Fatal(err)
		}
		for i := 0; i < perDay; i++ {
			at := day.Add(-time.Duration(i) * time.Minute)
			id := fmt.Sprintf("0199%04x-%04x-7000-8000-%012x", d, i, n)
			name := "rollout-" + at.Format("2006-01-02T15-04-05") + "-" + id + ".jsonl"
			file := filepath.Join(dir, name)
			line := `{"timestamp":"` + at.UTC().Format(time.RFC3339) + `","type":"session_meta","payload":{"id":"` + id +
				`","timestamp":"` + at.UTC().Format(time.RFC3339) + `","cwd":"/work/p` + strconv.Itoa(i%9) + `","originator":"codex-tui","source":"cli"}}` + "\n"
			if err := os.WriteFile(file, []byte(line), 0o644); err != nil {
				tb.Fatal(err)
			}
			mt := at
			if n%(days*perDay/max(fresh, 1)) == 0 && fresh > 0 {
				mt = now.Add(-time.Duration(n%50) * time.Second) // resumed: an old file written now
			}
			if err := os.Chtimes(file, mt, mt); err != nil {
				tb.Fatal(err)
			}
			n++
		}
		// A file that is not a rollout, and a folder that is not a day.
		os.WriteFile(filepath.Join(dir, ".DS_Store"), nil, 0o644)
	}
	os.MkdirAll(filepath.Join(home, ".codex", "sessions", "tmp"), 0o755)
	return home, now
}

func newTreeFinder(home string, now time.Time) *CodexSessionFinder {
	return NewCodexSessionFinder(CodexSessionFinderDeps{
		Home:      home,
		Now:       func() float64 { return float64(now.UnixMilli()) },
		Processes: func() ([]CodexProcess, error) { return nil, nil },
		Threads:   func() ([]CodexThread, error) { return nil, nil },
		Homes:     func() []string { return []string{filepath.Join(home, ".codex")} },
	})
}

// BenchmarkCodexWrittenWalk is one walk of written(): what the finder does
// when its 30 s list has run out and a working Codex pane is unmatched.
func BenchmarkCodexWrittenWalk(b *testing.B) {
	home, now := codexTree(b, b.TempDir(), 149, 120, 54)
	f := newTreeFinder(home, now)
	since := float64(now.Add(-time.Hour).UnixMilli())
	t := float64(now.UnixMilli())
	if got := len(f.written(since, t)); got < 50 {
		b.Fatalf("written found %d", got)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		f.writtenCache = nil
		f.written(since, t)
	}
}

// BenchmarkCodexRecentAll is recentAll over the last two days.
func BenchmarkCodexRecentAll(b *testing.B) {
	home, now := codexTree(b, b.TempDir(), 149, 120, 54)
	f := newTreeFinder(home, now)
	since := float64(now.Add(-2 * 24 * time.Hour).UnixMilli())
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		f.recentAll(since)
	}
}

// TestStatRolloutsLikeStat: a folder's rollouts read in bulk are those
// List and Stat give, with the same times and sizes: links followed, a
// folder or a broken link as Stat has them, more than a buffer's worth.
func TestStatRolloutsLikeStat(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, size int, mt time.Time) {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, make([]byte, size), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, mt, mt); err != nil {
			t.Fatal(err)
		}
	}
	base := time.Date(2026, 7, 1, 0, 0, 0, 123456789, time.UTC)
	for i := 0; i < 1500; i++ {
		write(fmt.Sprintf("rollout-2026-07-01T00-00-00-%06d-%s.jsonl", i, strings.Repeat("x", i%90)), i*37, base.Add(time.Duration(i)*time.Second+time.Duration(i)*time.Nanosecond))
	}
	write("rollout-é中文.jsonl", 5, base)
	write("notes.txt", 3, base)
	write("rollout-x.json", 3, base)
	os.Mkdir(filepath.Join(dir, "rollout-dir.jsonl"), 0o755)
	os.Symlink(filepath.Join(dir, "rollout-2026-07-01T00-00-00-000007-xxxxxxx.jsonl"), filepath.Join(dir, "rollout-link.jsonl"))
	os.Symlink(filepath.Join(dir, "gone"), filepath.Join(dir, "rollout-broken.jsonl"))

	fs := *LocalRolloutFiles
	fs.statDir = nil
	f := &CodexSessionFinder{d: CodexSessionFinderDeps{Files: &fs}}
	want := f.rolloutsIn(dir)
	got, ok := statRollouts(dir)
	if runtime.GOOS != "darwin" {
		if ok {
			t.Fatal("bulk read off darwin")
		}
		return
	}
	if !ok {
		t.Fatal("bulk read failed")
	}
	if len(want) != 1504 {
		t.Fatalf("List+Stat found %d", len(want))
	}
	if !reflect.DeepEqual(got, want) {
		for i := range min(len(got), len(want)) {
			if got[i] != want[i] {
				t.Fatalf("at %d: got %+v want %+v", i, got[i], want[i])
			}
		}
		t.Fatalf("got %d, want %d", len(got), len(want))
	}
	if _, ok := statRollouts(filepath.Join(dir, "missing")); ok {
		t.Fatal("a missing folder read")
	}
}

// TestCodexWalkLikeListStat: written and recentAll give the same rollouts
// with the bulk read as listing and stat'ing.
func TestCodexWalkLikeListStat(t *testing.T) {
	home, now := codexTree(t, t.TempDir(), 12, 40, 9)
	fs := *LocalRolloutFiles
	fs.statDir = nil
	slow := newTreeFinder(home, now)
	slow.d.Files = &fs
	fast := newTreeFinder(home, now)
	ms := float64(now.UnixMilli())
	for _, since := range []float64{ms - 3_600_000, ms - 3*dayMs, 0} {
		a, b := slow.written(since, ms), fast.written(since, ms)
		if len(a) == 0 || !reflect.DeepEqual(a, b) {
			t.Fatalf("written(%v): %d vs %d", since, len(a), len(b))
		}
		slow.writtenCache, fast.writtenCache = nil, nil
		a, b = slow.recentAll(since), fast.recentAll(since)
		if !reflect.DeepEqual(a, b) {
			t.Fatalf("recentAll(%v): %d vs %d", since, len(a), len(b))
		}
	}
}

// TestIsDigitsLikeRegexp: isDigits is /^\d+$/ (ASCII digits only).
func TestIsDigitsLikeRegexp(t *testing.T) {
	re := regexp.MustCompile(`^\d+$`)
	for _, s := range []string{"", "0", "01", "2026", "12a", "a12", " 1", "1 ", "12\n", "\n12", "١٢", "１２", "-1", "1.5", "+1"} {
		if got, want := isDigits(s), re.MatchString(s); got != want {
			t.Errorf("isDigits(%q) = %v, want %v", s, got, want)
		}
	}
}
