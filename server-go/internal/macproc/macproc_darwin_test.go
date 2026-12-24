package macproc

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

// pgrep is pgrep itself.
func pgrep(args ...string) map[string]bool {
	out, _ := exec.Command("pgrep", args...).Output()
	return setOf(string(out))
}

func setOf(pids string) map[string]bool {
	set := map[string]bool{}
	for _, p := range strings.Fields(pids) {
		set[p] = true
	}
	return set
}

// mineOnly are the pids of this user's processes.
func mineOnly(t *testing.T) map[string]bool {
	out, err := exec.Command("ps", "-U", strconv.Itoa(os.Getuid()), "-o", "pid=").Output()
	if err != nil {
		t.Fatal(err)
	}
	return setOf(string(out))
}

// Grep lists what pgrep does, by name and by command line. A process may
// come or go between the looks: what ours lists must be in either of
// pgrep's lists, and what both of pgrep's have in ours.
func TestGrepAsPgrep(t *testing.T) {
	if _, err := exec.LookPath("pgrep"); err != nil {
		t.Skip("no pgrep")
	}
	probe := exec.Command("/bin/sh", "-c", "sleep 30; :", "macproc probe", "", "two\n\tlines", "--end")
	if err := probe.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { probe.Process.Kill(); probe.Wait() }()
	pid := strconv.Itoa(probe.Process.Pid)
	renamed := exec.Command("/bin/sleep", "30")
	renamed.Args[0] = "/x/renamed one"
	if err := renamed.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { renamed.Process.Kill(); renamed.Wait() }()
	time.Sleep(200 * time.Millisecond)
	mine := mineOnly(t)
	for _, c := range []struct {
		pattern string
		found   bool // the probe, by its command line
	}{
		{"^renamed one$", false}, {"claude", false}, {"codex", false}, {"^sleep$", false}, {"zsh", false}, {".", true},
		{"launchd", false}, {"kernel_task", false}, {"Contents", false}, {"BackgroundTaskManagementAgent", false},
		{"^io.tailscale.ipn$", false}, {"(^|/)(agy|antigravity|antigravity-cli)( |$)", false}, {"[A-Z][a-z]+[A-Z]", false},
		{"macproc probe two", true}, {"[-]-end$", true}, {"(^|/)sh( |$)", true}, {"lines --end", true}, {"probe  two", false},
	} {
		for _, args := range [][]string{{c.pattern}, {"-f", c.pattern}} {
			before := pgrep(args...)
			text, ok := Grep(args)
			after := pgrep(args...)
			if !ok {
				t.Fatalf("%q: not read", args)
			}
			ours := setOf(text)
			for p := range ours {
				if !before[p] && !after[p] && mine[p] {
					t.Errorf("%q: %s listed, pgrep doesn't", args, p)
				}
			}
			for p := range before {
				if after[p] && !ours[p] && mine[p] {
					what, _ := exec.Command("ps", "-ww", "-o", "pid=,ppid=,etime=,command=", "-p", p).Output()
					t.Errorf("%q: %s not listed, pgrep does (%.200s)", args, p, what)
				}
			}
			if len(args) == 2 && ours[pid] != c.found {
				t.Errorf("%q: the probe %v, want %v", args, ours[pid], c.found)
			}
			if again, _ := Grep(args); len(ours) > 0 && again == "" {
				t.Errorf("%q: nothing the second time", args)
			}
			t.Logf("%q: %d of pgrep's %d", args, len(ours), len(after))
		}
	}
	for _, args := range [][]string{{}, {"-x", "a"}, {"-f"}, {"a", "b"}, {"-f", "-x"}, {"("}, {"-f", "a", "b"}} {
		if _, ok := Grep(args); ok {
			t.Errorf("%q taken", args)
		}
	}
}

// A process seen is not read again until it is a minute old in the list,
// a new one is found at once, and one that is gone is forgotten.
func TestGrepReadsNewProcessesOnly(t *testing.T) {
	const pattern = "macproc-late-one"
	greps.by = nil // what an earlier run of the test saw
	if text, _ := Grep([]string{"-f", pattern}); text != "" {
		t.Fatalf("%q before it runs", text)
	}
	g := grepOf(pattern, true)
	first := g.reads
	if first < 20 {
		t.Fatalf("%d read", first)
	}
	probe := exec.Command("/bin/sh", "-c", "sleep 30; :", pattern)
	if err := probe.Start(); err != nil {
		t.Fatal(err)
	}
	pid := strconv.Itoa(probe.Process.Pid)
	deadline := time.Now().Add(5 * time.Second)
	for {
		if text, _ := Grep([]string{"-f", pattern}); setOf(text)[pid] {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("not found")
		}
	}
	now := time.Now().Add(settled)
	g.look(now)
	g.reads = 0
	g.look(now.Add(time.Second))
	if g.reads > first/4 {
		t.Errorf("%d of %d read again a second later", g.reads, first)
	}
	g.reads = 0
	g.look(now.Add(2 * readAgain))
	if g.reads < first/2 {
		t.Errorf("only %d of %d read again two minutes later", g.reads, first)
	}
	probe.Process.Kill()
	probe.Wait()
	if text, _ := Grep([]string{"-f", pattern}); setOf(text)[pid] {
		t.Error("listed after it was over")
	}
	n, _ := strconv.Atoi(pid)
	if _, ok := g.seen[int32(n)]; ok {
		t.Error("kept after it was over")
	}
}

// A look that waits for a process is left behind, and pgrep asked, until it
// is over.
func TestGrepDoesNotWaitForever(t *testing.T) {
	const pattern = "macproc-no-such-one"
	greps.by = nil
	g := grepOf(pattern, false)
	g.since.Store(time.Now().Add(-longest - time.Second).UnixMilli())
	if _, ok := Grep([]string{pattern}); ok {
		t.Error("answered beside a look that is stuck")
	}
	g.since.Store(0)
	if text, ok := Grep([]string{pattern}); !ok || text != "" {
		t.Errorf("%q %v after it", text, ok)
	}
	hold := make(chan struct{})
	defer close(hold)
	if _, ok := within(20*time.Millisecond, func() int { <-hold; return 1 }); ok {
		t.Error("waited")
	}
	if n, ok := within(time.Second, func() int { return 7 }); !ok || n != 7 {
		t.Error(n, ok)
	}
}

func TestSpaced(t *testing.T) {
	for raw, want := range map[string]string{
		"x\x00--a": "x --a", "x\x00\x00b c": "x b c", "title\x00\x00": "title", "": "", "\x00x": "x",
	} {
		if got := string(spaced([]byte(raw))); got != want {
			t.Errorf("%q: %q, want %q", raw, got, want)
		}
	}
}

func TestWords(t *testing.T) {
	for _, c := range []struct{ raw, want string }{
		{"\x02\x00\x00\x00/bin/x\x00\x00\x00x\x00--a\x00HOME=/\x00", "x --a"},
		{"\x03\x00\x00\x00/bin/x\x00x\x00\x00b c\x00HOME=/\x00", "x  b c"},
		{"\x03\x00\x00\x00/bin/x\x00title\x00\x00\x00\x00\x00", "title  "}, // process.title over the words
		{"\x03\x00\x00\x00/bin/x\x00x\x00cut", "x cut"},
		{"\x02\x00\x00\x00/bin/x\x00x\x00a\n\tb\x01\x7f\x00", `x a\012\011b^A^?`},
		{"\x00\x00\x00\x00/bin/x\x00x\x00", ""},
		{"\x01\x00\x00\x00/bin/x\x00\x00\x00", ""},
		{"\x01\x00\x00\x00/bin/x", ""},
		{"\x01", ""},
	} {
		if got := asPs(words([]byte(c.raw))); got != c.want {
			t.Errorf("%q: %q, want %q", c.raw, got, c.want)
		}
	}
}

func BenchmarkCommand(b *testing.B) {
	pid := os.Getpid()
	b.ReportAllocs()
	for b.Loop() {
		Command(pid)
	}
}

func BenchmarkGrep(b *testing.B) {
	for _, args := range [][]string{{"codex"}, {"-f", "claude"}} {
		b.Run("pgrep "+strings.Join(args, " "), func(b *testing.B) {
			for b.Loop() {
				exec.Command("pgrep", args...).Output()
			}
		})
		b.Run("native "+strings.Join(args, " "), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				Grep(args)
			}
		})
	}
}
