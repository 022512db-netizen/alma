package herdrtranscript

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// keepSeenHomes restores the Codex homes noted before the test.
func keepSeenHomes(t *testing.T) {
	seenMu.Lock()
	was := append([]string(nil), seenHomes...)
	seenMu.Unlock()
	t.Cleanup(func() {
		seenMu.Lock()
		seenHomes = was
		seenMu.Unlock()
	})
}

func TestScanCodexProcessesDarwin(t *testing.T) {
	keepSeenHomes(t)
	var mu sync.Mutex
	var calls []string
	run := func(name string, args ...string) string {
		mu.Lock()
		calls = append(calls, name+" "+strings.Join(args, " "))
		mu.Unlock()
		switch name {
		case "pgrep":
			return "100\n200\n201\n"
		case "lsof":
			return "p100\nn/x/.codex/sessions/2026/10/30/rollout-2026-10-30T10-00-00-a.jsonl\nn/x/.codex/sessions/2026/10/30/rollout-2026-10-30T11-00-00-b.jsonl\np200\nn/dev/null\n"
		case "ps":
			return "  100 Fri Oct 30 12:00:00 2026     /opt/homebrew/bin/codex resume TERM=xterm HERDR_PANE_ID=w1:a CODEX_HOME=/x/.codex HOME=/u\n" +
				"  200 Fri Oct 30 12:00:01 2026     /u/.codex/packages/app-server-daemon/releases/0.171.0-aarch64-apple-darwin/bin/codex app-server --listen unix:// --managed-daemon HERDR_PANE_ID=w1:a\n" +
				"  201 Fri Oct 30 12:00:01 2026     /u/.codex/packages/app-server-daemon/releases/0.171.0-aarch64-apple-darwin/bin/codex app-server daemon pid-update-loop HERDR_PANE_ID=w1:a\n"
		}
		return ""
	}
	got := ScanCodexProcesses(CodexScan{GOOS: "darwin", Run: run, Zone: time.UTC})
	at := float64(time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC).UnixMilli())
	want := []CodexProcess{
		{PaneID: "w1:a", Home: "/x/.codex", Resumed: true, Started: at, Rollout: "/x/.codex/sessions/2026/10/30/rollout-2026-10-30T11-00-00-b.jsonl"},
		{PaneID: "w1:a", Daemon: true, Started: at + 1000},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
	if len(calls) != 3 || calls[0] != "pgrep codex" {
		t.Fatalf("calls %q", calls)
	}
	for _, c := range calls[1:] {
		if c != "lsof -a -p 100,200,201 -d 0-999 -Fpn" && c != "ps -ww -E -o pid=,lstart=,command= -p 100,200,201" {
			t.Fatalf("call %q", c)
		}
	}
	found := false
	for _, h := range SeenCodexHomes() {
		found = found || h == "/x/.codex"
	}
	if !found {
		t.Fatalf("homes %q", SeenCodexHomes())
	}
}

func TestScanCodexProcessesNone(t *testing.T) {
	n := 0
	run := func(name string, args ...string) string { n++; return "\n" }
	if got := ScanCodexProcesses(CodexScan{GOOS: "darwin", Run: run}); got != nil || n != 1 {
		t.Fatalf("no pids: %+v after %d calls", got, n)
	}
	n = 0
	if got := ScanCodexProcesses(CodexScan{GOOS: "windows", Run: run}); got != nil || n != 0 {
		t.Fatalf("windows: %+v after %d calls", got, n)
	}
}

// procStat is a /proc/PID/stat line whose start time is ticks.
func procStat(pid, comm, ticks string) string {
	return pid + " (" + comm + ") S" + strings.Repeat(" 1", 18) + " " + ticks + " 1000 200 18446744073709551615\n"
}

func TestScanCodexProcessesLinux(t *testing.T) {
	keepSeenHomes(t)
	root := t.TempDir()
	proc := filepath.Join(root, "proc")
	write := func(rel, text string) {
		p := filepath.Join(proc, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	link := func(rel, target string) {
		p := filepath.Join(proc, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.Symlink(target, p); err != nil {
			t.Fatal(err)
		}
	}
	write("stat", "cpu  1 2 3\nbtime 1793000000\nprocesses 9\n")
	home := filepath.Join(root, "h", ".codex")
	older := filepath.Join(home, "sessions/2026/10/30/rollout-2026-10-30T10-00-00-a.jsonl")
	newer := filepath.Join(home, "sessions/2026/10/30/rollout-2026-10-30T11-00-00-b.jsonl")
	// 100: a pane's Codex with two rollouts open and a name with ") (" in it.
	write("100/cmdline", "codex\x00resume\x0001a18dc8-bc13-7761-8ba1-d864c3c68b4c\x00")
	write("100/environ", "TERM=xterm\x00HERDR_PANE_ID=w1:a\x00HOME=/u\x00")
	write("100/stat", procStat("100", "co) (dex", "12345"))
	link("100/fd/0", "/dev/null")
	link("100/fd/7", newer)
	link("100/fd/9", older)
	// 200: the daemon.
	write("200/cmdline", "/u/.codex/bin/codex\x00app-server\x00--managed-daemon\x00")
	write("200/environ", "HC_TERMINAL_ID=t2\x00")
	write("200/stat", procStat("200", "codex", "500"))
	// 300: gone between pgrep and the read.
	write("300/cmdline", "codex\x00")
	// 400: no pane.
	write("400/cmdline", "codex\x00")
	write("400/environ", "TERM=xterm\x00")
	write("400/stat", procStat("400", "codex", "1"))
	// 500: no start time.
	write("500/cmdline", "codex\x00")
	write("500/environ", "HERDR_PANE_ID=w9\x00")
	write("500/stat", "500 (codex) S 1 2\n")
	run := func(name string, args ...string) string {
		if name != "pgrep" {
			t.Fatalf("ran %s", name)
		}
		return "100\n200\n300\n400\n500\n"
	}
	got := ScanCodexProcesses(CodexScan{GOOS: "linux", Run: run, Proc: proc})
	boot := 1793000000.0 * 1000
	want := []CodexProcess{
		{PaneID: "w1:a", Resume: "01a18dc8-bc13-7761-8ba1-d864c3c68b4c", Started: boot + 123450, Rollout: newer},
		{PaneID: "t2", Daemon: true, Started: boot + 5000},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
	found := false
	for _, h := range SeenCodexHomes() {
		found = found || h == home
	}
	if !found {
		t.Fatalf("homes %q, want %s", SeenCodexHomes(), home)
	}
	// No btime: nothing is known.
	write("stat", "cpu  1 2 3\n")
	if got := ScanCodexProcesses(CodexScan{GOOS: "linux", Run: run, Proc: proc}); got != nil {
		t.Fatalf("no btime: %+v", got)
	}
}

func TestProcStatNumbers(t *testing.T) {
	for _, c := range []struct {
		in   string
		want float64
		ok   bool
	}{{"12", 12, true}, {"", 0, true}, {" 7 ", 7, true}, {"1e3", 1000, true}, {"inf", 0, false}, {"nan", 0, false}, {"1_0", 0, false}, {"x", 0, false}} {
		got := jsNumberField([]string{c.in}, 0)
		if isFinite(got) != c.ok || (c.ok && got != c.want) {
			t.Errorf("Number(%q) = %v", c.in, got)
		}
	}
	if isFinite(jsNumberField(nil, 19)) {
		t.Error("a missing field is a number")
	}
	if f := procStatFields("1 (a) b) S 2 3"); !reflect.DeepEqual(f, []string{"S", "2", "3"}) {
		t.Errorf("fields %q", f)
	}
	if f := procStatFields("x"); !reflect.DeepEqual(f, []string{""}) {
		t.Errorf("no paren: %q", f)
	}
}

func TestCodexProcsShared(t *testing.T) {
	var mu sync.Mutex
	now := 1000.0
	scans := 0
	gate := make(chan []CodexProcess)
	panicNext := false
	c := &CodexProcs{
		GOOS: "linux",
		Now:  func() float64 { mu.Lock(); defer mu.Unlock(); return now },
		Scan: func() []CodexProcess {
			mu.Lock()
			scans++
			p := panicNext
			mu.Unlock()
			if p {
				panic("scan")
			}
			return <-gate
		},
	}
	scanned := func(n int) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			c.mu.Lock()
			idle := !c.refreshing
			c.mu.Unlock()
			mu.Lock()
			s := scans
			mu.Unlock()
			if idle && s == n {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("scans %d, want %d (refreshing %v)", s, n, !idle)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	first := []CodexProcess{{PaneID: "a", Started: 1}}
	if got := c.Get(); got != nil {
		t.Fatalf("cold: %+v", got)
	}
	if got := c.Get(); got != nil {
		t.Fatalf("cold, scanning: %+v", got)
	}
	gate <- first
	scanned(1)
	if got := c.Get(); !reflect.DeepEqual(got, first) {
		t.Fatalf("after the scan: %+v", got)
	}
	mu.Lock()
	now += 5000
	mu.Unlock()
	c.Get()
	scanned(1) // 5s is not stale yet
	mu.Lock()
	now += 1
	mu.Unlock()
	if got := c.Get(); !reflect.DeepEqual(got, first) {
		t.Fatalf("stale keeps the old list: %+v", got)
	}
	c.Get() // one scan at a time
	second := []CodexProcess{{PaneID: "b", Started: 2}}
	gate <- second
	scanned(2)
	if got := c.Get(); !reflect.DeepEqual(got, second) {
		t.Fatalf("after the second scan: %+v", got)
	}
	mu.Lock()
	now += 6000
	panicNext = true
	mu.Unlock()
	c.Get()
	scanned(3)
	c.mu.Lock()
	at := c.at
	c.mu.Unlock()
	if got := c.Get(); !reflect.DeepEqual(got, second) || at != now {
		t.Fatalf("a failed scan keeps the list and its time: %+v at %v", got, at)
	}
	if got := (&CodexProcs{GOOS: "windows", Scan: func() []CodexProcess { t.Fatal("scanned"); return nil }}).Get(); got != nil {
		t.Fatalf("windows: %+v", got)
	}
}
