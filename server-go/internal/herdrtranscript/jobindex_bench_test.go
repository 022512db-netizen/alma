//go:build !windows

package herdrtranscript

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// BenchmarkJobIndexPanes is the hub reading the latest page of each of 34
// Claude chats whose tails hold background-job notices (HQ has 34), round
// after round: each page's notice asks the job index for its call. An op
// is one round over every chat, with the background reads it started
// settled. JOBIDX_BENCH_DIR keeps the transcripts between runs.
func BenchmarkJobIndexPanes(b *testing.B) {
	const chats = 34
	dir := os.Getenv("JOBIDX_BENCH_DIR")
	if dir == "" {
		dir = b.TempDir()
	}
	files := make([]string, chats)
	filler := `{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"` + fmt.Sprintf("%-2000s", "x") + `"}]}}` + "\n"
	for i := range files {
		files[i] = filepath.Join(dir, fmt.Sprintf("chat-%02d.jsonl", i))
		if st, err := os.Stat(files[i]); err == nil && st.Size() > 12<<20 {
			continue
		}
		f, err := os.Create(files[i])
		if err != nil {
			b.Fatal(err)
		}
		w := bufio.NewWriterSize(f, 1<<20)
		use, job := fmt.Sprintf("tu%d", i), fmt.Sprintf("bj%d", i)
		for _, l := range launchLines(use, "Bash", `{"command":"make all"}`, "Command running in background with ID: "+job+".") {
			w.WriteString(l + "\n")
		}
		for n := 0; n < 12<<20; n += len(filler) {
			w.WriteString(filler)
		}
		w.WriteString(noticeLine(fmt.Sprintf("n%d", i), job) + "\n")
		if err := w.Flush(); err != nil {
			b.Fatal(err)
		}
		f.Close()
	}
	round := func() {
		for _, f := range files {
			if _, err := (&Transcript{Path: f}).ReadBefore(-1, 20); err != nil {
				b.Fatal(err)
			}
		}
		for _, f := range files {
			JobIndexSettled(f)
		}
	}
	round() // the first reads
	cpu := func() time.Duration {
		var ru syscall.Rusage
		syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
		return time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
	}
	b.ReportAllocs()
	b.ResetTimer()
	c0 := cpu()
	for range b.N {
		round()
	}
	b.ReportMetric(float64(cpu()-c0)/float64(b.N), "cpu-ns/op")
}

// BenchmarkOngoingPanes is GET /api/herdr/ongoing on a machine with 120 pi
// and omp chats (HQ's sleeping chats): each chat's goal read from its
// session, round after round. An op is one round.
func BenchmarkOngoingPanes(b *testing.B) {
	const chats = 120
	dir := b.TempDir()
	line := `{"type":"message","message":{"role":"assistant","content":[{"type":"text","text":"` + fmt.Sprintf("%-2000s", "x") + `"}]}}` + "\n"
	files := make([]string, chats)
	for i := range files {
		files[i] = filepath.Join(dir, fmt.Sprintf("pi-%03d.jsonl", i))
		buf := make([]byte, 0, 2<<20)
		for len(buf) < 2<<20 {
			buf = append(buf, line...)
		}
		if err := os.WriteFile(files[i], buf, 0o600); err != nil {
			b.Fatal(err)
		}
	}
	o := NewOngoingScan(func() float64 { return 1000 })
	round := func() {
		for _, f := range files {
			o.Detail(Pi, f, "", 1000)
		}
	}
	round()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		round()
	}
}
