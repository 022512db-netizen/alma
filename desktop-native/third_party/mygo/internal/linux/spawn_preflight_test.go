//go:build linux && (amd64 || arm64)

package linux

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
)

func TestSpawnCheck(t *testing.T) {
	n := func(v int) func() (int, bool) { return func() (int, bool) { return v, true } }
	u := func(v uint64) func() (uint64, bool) { return func() (uint64, bool) { return v, true } }
	none := func() (uint64, bool) { return 0, false }
	roomy := func() spawnProbes {
		return spawnProbes{
			fds: n(100), fdLimit: u(1024), mem: u(1 << 30),
			pids:  func() []pidsLevel { return []pidsLevel{{"/app.slice/x.scope", 100, 4915}, {"/", 500, 100000}} },
			tasks: u(800), taskLimit: u(32768),
			nproc: func() (uint64, uint64, bool) { return 300, 60000, true },
		}
	}
	if err := spawnCheck(roomy()); err != nil {
		t.Errorf("roomy: %v", err)
	}
	cases := []struct {
		name, want string
		edit       func(*spawnProbes)
	}{
		{"near the fd limit", "open files", func(p *spawnProbes) { p.fds = n(1000) }},
		{"low memory", "memory", func(p *spawnProbes) { p.mem = u(50 << 20) }},
		{"scope at pids.max", "pids.max 4915", func(p *spawnProbes) {
			p.pids = func() []pidsLevel { return []pidsLevel{{"/app.slice/x.scope", 4900, 4915}} }
		}},
		{"ancestor at pids.max", "/user.slice", func(p *spawnProbes) {
			p.pids = func() []pidsLevel { return []pidsLevel{{"/user.slice/a", 10, 9000}, {"/user.slice", 8990, 9000}} }
		}},
		{"machine at threads-max", "on the system", func(p *spawnProbes) { p.tasks = u(32760) }},
		{"user at RLIMIT_NPROC", "RLIMIT_NPROC", func(p *spawnProbes) {
			p.nproc = func() (uint64, uint64, bool) { return 4090, 4096, true }
		}},
		// alma-releases#548: every counter far from its limit, and the
		// spawn failed all the same.
		{"no child starts", "cannot start a process", func(p *spawnProbes) {
			p.start = func() error { return errors.New("fork/exec /bin/true: resource temporarily unavailable") }
		}},
	}
	for _, c := range cases {
		p := roomy()
		c.edit(&p)
		if err := spawnCheck(p); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	unknown := spawnProbes{
		fds: n(10), fdLimit: none, mem: none,
		pids:  func() []pidsLevel { return nil },
		tasks: none, taskLimit: none,
		nproc: func() (uint64, uint64, bool) { return 0, 0, false },
	}
	if err := spawnCheck(unknown); err != nil {
		t.Errorf("unknown limits pass: %v", err)
	}
	if err := spawnCheck(spawnProbes{}); err != nil {
		t.Errorf("no probes pass: %v", err)
	}
}

// TestStartChild: a child starts here; with no descriptor left for its
// pipes the start fails, and startChild says so instead of passing.
func TestStartChild(t *testing.T) {
	if err := startChild(); err != nil {
		t.Fatalf("startChild: %v", err)
	}
	var old syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &old); err != nil {
		t.Skip(err)
	}
	n, ok := openFDs()
	if !ok {
		t.Skip("no /proc/self/fd")
	}
	tight := old
	tight.Cur = uint64(n) // openFDs' own descriptor is closed again
	if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &tight); err != nil {
		t.Skip(err)
	}
	err := startChild()
	if e := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &old); e != nil {
		t.Fatal(e)
	}
	if err == nil {
		t.Fatal("startChild passed with no descriptor to spare")
	}
}

func TestCgroupPids(t *testing.T) {
	root := t.TempDir()
	write := func(rel, s string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("proc/cgroup", "0::/user.slice/user-1000.slice/app.slice/alma.scope\n")
	write("cg/cgroup.controllers", "pids memory\n")
	write("cg/user.slice/user-1000.slice/app.slice/alma.scope/pids.max", "max\n")
	write("cg/user.slice/user-1000.slice/app.slice/alma.scope/pids.current", "40\n")
	write("cg/user.slice/user-1000.slice/pids.max", "10813\n")
	write("cg/user.slice/user-1000.slice/pids.current", "812\n")
	got := cgroupPids(filepath.Join(root, "proc/cgroup"), filepath.Join(root, "cg"))
	want := []pidsLevel{{"/user.slice/user-1000.slice", 812, 10813}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}

	// cgroup v1 only: the v2 line is "0::/" with no unified mount
	write("proc/v1", "12:pids:/user.slice\n0::/\n")
	if got := cgroupPids(filepath.Join(root, "proc/v1"), filepath.Join(root, "nothing")); got != nil {
		t.Errorf("no cgroup2 mount: %v", got)
	}
	// hybrid: cgroup2 under unified/
	write("hy/unified/cgroup.controllers", "\n")
	write("hy/unified/a/pids.max", "100\n")
	write("hy/unified/a/pids.current", "7\n")
	write("proc/hy", "1:name=systemd:/a\n0::/a\n")
	if got := cgroupPids(filepath.Join(root, "proc/hy"), filepath.Join(root, "hy")); !reflect.DeepEqual(got, []pidsLevel{{"/a", 7, 100}}) {
		t.Errorf("hybrid: %v", got)
	}
}

func TestParseLoadavgTasks(t *testing.T) {
	if n, ok := parseLoadavgTasks("0.52 0.58 0.59 3/1234 56789\n"); !ok || n != 1234 {
		t.Errorf("got %d %v", n, ok)
	}
	if _, ok := parseLoadavgTasks("garbage"); ok {
		t.Error("garbage parsed")
	}
}

func TestCountUserTasks(t *testing.T) {
	root := t.TempDir()
	proc := func(pid, uid, threads string) {
		d := filepath.Join(root, pid)
		_ = os.MkdirAll(d, 0o755)
		_ = os.WriteFile(filepath.Join(d, "status"), []byte("Name:\tx\nUid:\t"+uid+"\t"+uid+"\t"+uid+"\t"+uid+"\nThreads:\t"+threads+"\n"), 0o644)
	}
	proc("1", "0", "1")
	proc("100", "1000", "40")
	proc("101", "1000", "3")
	proc("102", "1001", "9")
	_ = os.MkdirAll(filepath.Join(root, "self"), 0o755)
	if n, ok := countUserTasks(root, 1000); !ok || n != 43 {
		t.Errorf("got %d %v", n, ok)
	}
}

func TestParseMeminfo(t *testing.T) {
	got, ok := parseMeminfo(strings.NewReader("MemTotal: 1000 kB\nMemAvailable:   2048 kB\nSwapFree: 1024 kB\n"))
	if !ok || got != 3072<<10 {
		t.Errorf("got %d %v", got, ok)
	}
	if _, ok := parseMeminfo(strings.NewReader("MemTotal: 1 kB\n")); ok {
		t.Error("no MemAvailable should be unknown")
	}
}

func TestSpawnPreflightHere(t *testing.T) {
	if err := spawnPreflight(); err != nil {
		t.Errorf("this machine: %v", err)
	}
}
