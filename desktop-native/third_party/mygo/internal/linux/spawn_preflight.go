//go:build linux && (amd64 || arm64)

package linux

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// A persistent data store makes WebKit start a network process for it, and
// GLib's GSubprocess asserts — abort(), no error to return — when that
// spawn fails: out of file descriptors, or out of memory (a machine whose
// swap is full, where the earlier network process was just killed). The
// process died with
//
//	GLib-GIO:ERROR:gsubprocess.c:415:initable_init: assertion failed: (success == (self->pid != 0))
//
// from NewDataStore (alma-releases#548). What can be seen before the spawn
// is checked here, so the store fails with an error the caller can live
// with instead of taking the app down.
//
// 0.4.900 checked descriptors and memory, and the abort still came
// (0.4.925) with both in hand: a spawn also needs a task — fork fails
// with EAGAIN when the process's cgroup is at pids.max (systemd's
// TasksMax: an app scope gets 15% of the kernel's limit, a few thousand,
// shared with every agent and terminal the app starts), when the user is
// at RLIMIT_NPROC, or the machine at threads-max / pid_max.
//
// 0.4.925 still aborted there with every one of those far from its limit
// (17 GB available, 9 of 32251 tasks): a spawn fails for reasons no
// counter shows. So, last, a child is actually started — /bin/true, run
// to its end — and a store whose network process could not start now is
// refused with that error rather than left to GLib's abort.
const (
	// spawnFDHeadroom: descriptors a spawn and its pipes need, with margin.
	spawnFDHeadroom = 64
	// spawnMinMemory: memory (RAM available + free swap) a network process
	// needs to start.
	spawnMinMemory = 96 << 20
	// spawnTaskHeadroom: tasks (processes and threads) a network process
	// starts with, with margin.
	spawnTaskHeadroom = 64
)

// spawnPreflight reports why a WebKit helper process would not start now,
// or nil.
func spawnPreflight() error {
	return spawnCheck(spawnProbes{
		fds:       openFDs,
		fdLimit:   fdLimit,
		mem:       availableMemory,
		pids:      func() []pidsLevel { return cgroupPids("/proc/self/cgroup", "/sys/fs/cgroup") },
		tasks:     systemTasks,
		taskLimit: systemTaskLimit,
		nproc:     userProcs,
		start:     startChild,
	})
}

// spawnProbes are what spawnCheck looks at; a probe that cannot tell
// returns ok false (or nothing), and its check passes.
type spawnProbes struct {
	fds       func() (int, bool)
	fdLimit   func() (uint64, bool)
	mem       func() (uint64, bool)
	pids      func() []pidsLevel            // the process's cgroup and its ancestors
	tasks     func() (uint64, bool)         // tasks on the machine
	taskLimit func() (uint64, bool)         // min(threads-max, pid_max)
	nproc     func() (uint64, uint64, bool) // the user's tasks, RLIMIT_NPROC
	start     func() error                  // starts a child and waits for it
}

// pidsLevel is one cgroup's pids.current and a numeric pids.max.
type pidsLevel struct {
	path     string
	cur, max uint64
}

func spawnCheck(p spawnProbes) error {
	if p.fds != nil && p.fdLimit != nil {
		if n, ok := p.fds(); ok {
			if lim, ok := p.fdLimit(); ok && uint64(n)+spawnFDHeadroom > lim {
				return fmt.Errorf("too many open files to start a WebKit process (%d of %d)", n, lim)
			}
		}
	}
	if p.mem != nil {
		if m, ok := p.mem(); ok && m < spawnMinMemory {
			return fmt.Errorf("too little memory to start a WebKit process (%d MB available)", m>>20)
		}
	}
	if p.pids != nil {
		for _, l := range p.pids() {
			if l.cur+spawnTaskHeadroom > l.max {
				return fmt.Errorf("too many processes in cgroup %s to start a WebKit process (%d of pids.max %d)", l.path, l.cur, l.max)
			}
		}
	}
	if p.tasks != nil && p.taskLimit != nil {
		if n, ok := p.tasks(); ok {
			if lim, ok := p.taskLimit(); ok && n+spawnTaskHeadroom > lim {
				return fmt.Errorf("too many processes on the system to start a WebKit process (%d of %d)", n, lim)
			}
		}
	}
	if p.nproc != nil {
		if n, lim, ok := p.nproc(); ok && n+spawnTaskHeadroom > lim {
			return fmt.Errorf("too many processes for this user to start a WebKit process (%d of RLIMIT_NPROC %d)", n, lim)
		}
	}
	if p.start != nil {
		if err := p.start(); err != nil {
			return fmt.Errorf("cannot start a process now, so no WebKit process either: %w", err)
		}
	}
	return nil
}

// startChild starts /bin/true and waits for it: an error is a child that
// could not be started (fork, exec), which the network process's spawn
// would meet too. A child that ran and failed, or no true to run, passes.
func startChild() error {
	path := ""
	for _, p := range []string{"/bin/true", "/usr/bin/true"} {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			path = p
			break
		}
	}
	if path == "" {
		return nil
	}
	err := exec.Command(path).Run()
	var exit *exec.ExitError
	if err == nil || errors.As(err, &exit) {
		return nil
	}
	return err
}

// cgroupPids reads the cgroup v2 path of the process from cgroupFile
// (/proc/self/cgroup's "0::/path" line) and returns every level from it
// up to the root, under mount, that has a numeric pids.max.
func cgroupPids(cgroupFile, mount string) []pidsLevel {
	b, err := os.ReadFile(cgroupFile)
	if err != nil {
		return nil
	}
	var rel string
	found := false
	for _, line := range strings.Split(string(b), "\n") {
		if r, ok := strings.CutPrefix(line, "0::"); ok {
			rel, found = r, true
			break
		}
	}
	if !found {
		return nil
	}
	if _, err := os.Stat(filepath.Join(mount, "cgroup.controllers")); err != nil {
		// a hybrid hierarchy keeps cgroup v2 apart
		if _, err := os.Stat(filepath.Join(mount, "unified", "cgroup.controllers")); err != nil {
			return nil
		}
		mount = filepath.Join(mount, "unified")
	}
	var out []pidsLevel
	for dir := filepath.Clean("/" + rel); ; dir = filepath.Dir(dir) {
		full := filepath.Join(mount, dir)
		if max, ok := readUint(filepath.Join(full, "pids.max")); ok {
			if cur, ok := readUint(filepath.Join(full, "pids.current")); ok {
				out = append(out, pidsLevel{path: dir, cur: cur, max: max})
			}
		}
		if dir == "/" {
			break
		}
	}
	return out
}

// readUint reads a file holding one number; "max" and anything else is
// not one.
func readUint(path string) (uint64, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	n, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
	return n, err == nil
}

// systemTasks is the number of tasks on the machine: the total in
// /proc/loadavg's "running/total" field.
func systemTasks() (uint64, bool) {
	b, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return 0, false
	}
	return parseLoadavgTasks(string(b))
}

func parseLoadavgTasks(s string) (uint64, bool) {
	f := strings.Fields(s)
	if len(f) < 4 {
		return 0, false
	}
	_, total, ok := strings.Cut(f[3], "/")
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseUint(total, 10, 64)
	return n, err == nil
}

// systemTaskLimit is the lower of kernel.threads-max and kernel.pid_max.
func systemTaskLimit() (uint64, bool) {
	tm, ok1 := readUint("/proc/sys/kernel/threads-max")
	pm, ok2 := readUint("/proc/sys/kernel/pid_max")
	switch {
	case ok1 && ok2:
		return min(tm, pm), true
	case ok1:
		return tm, true
	case ok2:
		return pm, true
	}
	return 0, false
}

// userProcs counts the tasks of the real user against RLIMIT_NPROC, which
// fork checks for a user that isn't root; unlimited is not checked.
func userProcs() (uint64, uint64, bool) {
	var r syscall.Rlimit
	const rlimitNproc = 6 // RLIMIT_NPROC
	if err := syscall.Getrlimit(rlimitNproc, &r); err != nil || r.Cur == ^uint64(0) || r.Cur == 0 {
		return 0, 0, false
	}
	uid := os.Getuid()
	if uid == 0 {
		return 0, 0, false
	}
	n, ok := countUserTasks("/proc", uid)
	return n, r.Cur, ok
}

// countUserTasks adds up the Threads of every process under proc whose
// real uid is uid.
func countUserTasks(proc string, uid int) (uint64, bool) {
	ents, err := os.ReadDir(proc)
	if err != nil {
		return 0, false
	}
	want := strconv.Itoa(uid)
	var n uint64
	for _, e := range ents {
		if c := e.Name()[0]; c < '0' || c > '9' {
			continue
		}
		b, err := os.ReadFile(filepath.Join(proc, e.Name(), "status"))
		if err != nil {
			continue // gone
		}
		var mine bool
		var threads uint64
		for _, line := range strings.Split(string(b), "\n") {
			if v, ok := strings.CutPrefix(line, "Uid:"); ok {
				f := strings.Fields(v)
				mine = len(f) > 0 && f[0] == want
			} else if v, ok := strings.CutPrefix(line, "Threads:"); ok {
				threads, _ = strconv.ParseUint(strings.TrimSpace(v), 10, 64)
			}
		}
		if mine {
			n += max(threads, 1)
		}
	}
	return n, true
}

func openFDs() (int, bool) {
	f, err := os.Open("/proc/self/fd")
	if err != nil {
		return 0, false
	}
	defer f.Close()
	names, err := f.Readdirnames(-1)
	if err != nil {
		return 0, false
	}
	return len(names), true
}

func fdLimit() (uint64, bool) {
	var r syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &r); err != nil || r.Cur == 0 {
		return 0, false
	}
	return r.Cur, true
}

// availableMemory is MemAvailable + SwapFree from /proc/meminfo.
func availableMemory() (uint64, bool) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, false
	}
	defer f.Close()
	return parseMeminfo(f)
}

func parseMeminfo(r interface{ Read([]byte) (int, error) }) (uint64, bool) {
	var avail, swap uint64
	var haveAvail bool
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), ":")
		if !ok {
			continue
		}
		fields := strings.Fields(v)
		if len(fields) == 0 {
			continue
		}
		n, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			continue
		}
		switch k {
		case "MemAvailable":
			avail, haveAvail = n<<10, true
		case "SwapFree":
			swap = n << 10
		}
	}
	return avail + swap, haveAvail
}
