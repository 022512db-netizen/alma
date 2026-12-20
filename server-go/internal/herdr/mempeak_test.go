package herdr

import (
	"bufio"
	"encoding/json"
	"os"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Peak-memory measurements of reads over a long agent session, run only
// with ALMA_PERF_MEM_MB set (the synthetic transcript's size in MB):
//
//	ALMA_PERF_MEM_MB=512 go test -run 'PeakMem' -v ./internal/herdr/
//
// The transcript mixes what a long Claude Code session holds: replies,
// Bash calls and their output (a few large), and the lines the chat
// skips (attachments, request blobs).

// synthClaude writes about size bytes of Claude Code session lines to
// path, with a finished `alma send file` for each of sends spread through
// it, and returns the number of lines.
func synthClaude(t testing.TB, path string, size int64, sends []string) int {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w := bufio.NewWriterSize(f, 1<<20)
	line := func(v any) int {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		w.Write(b)
		w.WriteByte('\n')
		return len(b) + 1
	}
	text := strings.Repeat("The change keeps the reply as it was and reads less. ", 20)
	out := strings.Repeat("ok  \tgithub.com/x/y/internal/pkg\t0.412s\n", 100)
	big := strings.Repeat("0123456789abcdef", 300<<10/16)
	blob := strings.Repeat("Zm9vYmFy", 12<<10/8)
	var n int64
	lines := 0
	sendEvery := int64(0)
	if len(sends) > 0 {
		sendEvery = size / int64(len(sends)+1)
	}
	nextSend := sendEvery
	for i := 0; n < size; i++ {
		id := "toolu_" + strconv.Itoa(i)
		ts := "2026-12-21T01:00:00.000Z"
		cmd := "go test ./internal/pkg/"
		if len(sends) > 0 && sendEvery > 0 && n >= nextSend {
			cmd = `cd /w && alma send file "` + sends[0] + `"`
			sends = sends[1:]
			nextSend += sendEvery
		}
		n += int64(line(map[string]any{"type": "assistant", "uuid": "a-" + id, "timestamp": ts,
			"message": map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": text}}}}))
		n += int64(line(map[string]any{"type": "assistant", "uuid": "c-" + id, "timestamp": ts,
			"message": map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "tool_use", "id": id, "name": "Bash", "input": map[string]any{"command": cmd}}}}}))
		res := out
		if i%40 == 39 {
			res = big
		}
		n += int64(line(map[string]any{"type": "user", "uuid": "r-" + id, "timestamp": ts,
			"message": map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": id, "content": res, "is_error": false}}}}))
		n += int64(line(map[string]any{"type": "attachment", "uuid": "t-" + id, "timestamp": ts, "attachment": map[string]any{"type": "hook", "blob": blob}}))
		lines += 4
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	return lines
}

// memPeak runs fn and reports the most heap its objects took at once
// (sampled every 200 µs, over what was live before) and what it allocated.
func memPeak(fn func()) (peak, alloc uint64) {
	runtime.GC()
	runtime.GC()
	s := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}, {Name: "/gc/heap/allocs:bytes"}}
	metrics.Read(s)
	base, alloc0 := s[0].Value.Uint64(), s[1].Value.Uint64()
	var top atomic.Uint64
	top.Store(base)
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		ss := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
		tk := time.NewTicker(200 * time.Microsecond)
		defer tk.Stop()
		for {
			metrics.Read(ss)
			if v := ss[0].Value.Uint64(); v > top.Load() {
				top.Store(v)
			}
			select {
			case <-stop:
				return
			case <-tk.C:
			}
		}
	}()
	fn()
	close(stop)
	<-done
	metrics.Read(s)
	if v := s[0].Value.Uint64(); v > top.Load() {
		top.Store(v)
	}
	return top.Load() - base, s[1].Value.Uint64() - alloc0
}

func perfMemMB(t *testing.T) int64 {
	mbs := os.Getenv("ALMA_PERF_MEM_MB")
	if mbs == "" {
		t.Skip("ALMA_PERF_MEM_MB not set")
	}
	n, err := strconv.ParseInt(mbs, 10, 64)
	if err != nil || n <= 0 {
		t.Fatalf("ALMA_PERF_MEM_MB=%q", mbs)
	}
	return n
}

// The phone's card for a file an agent sent asks GET /api/herdr/sent,
// which reads the pane's whole session the first time.
func TestSentPeakMem(t *testing.T) {
	size := perfMemMB(t) << 20
	reg, root, transcript := sentSetup(t)
	report := root + "/out/report.pdf"
	write(t, report, "%PDF-1.7 report")
	lines := synthClaude(t, transcript, size, []string{root + "/out/a.pdf", report, root + "/out/b.pdf"})
	st, _ := os.Stat(transcript)
	old := debug.SetGCPercent(100)
	defer debug.SetGCPercent(old)
	peak, alloc := memPeak(func() { want(t, reg, "GET", sentURL("p1", report), "", "", 200) })
	t.Logf("sent first read: transcript %d MB (%d lines): peak heap %d MB, allocated %d MB", st.Size()>>20, lines, peak>>20, alloc>>20)
	appendTo(t, transcript, bashCall(t, "x1", "alma send file "+report)+bashResult(t, "x1", false))
	peak, alloc = memPeak(func() { want(t, reg, "GET", sentURL("p1", report), "", "", 200) })
	t.Logf("sent next read: peak heap %d KB, allocated %d KB", peak>>10, alloc>>10)
}
