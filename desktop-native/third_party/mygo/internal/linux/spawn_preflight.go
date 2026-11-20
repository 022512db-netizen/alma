//go:build linux && (amd64 || arm64)

package linux

import (
	"bufio"
	"fmt"
	"os"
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
const (
	// spawnFDHeadroom: descriptors a spawn and its pipes need, with margin.
	spawnFDHeadroom = 64
	// spawnMinMemory: memory (RAM available + free swap) a network process
	// needs to start.
	spawnMinMemory = 96 << 20
)

// spawnPreflight reports why a WebKit helper process would not start now,
// or nil.
func spawnPreflight() error {
	return spawnCheck(openFDs, fdLimit, availableMemory)
}

func spawnCheck(fds func() (int, bool), limit func() (uint64, bool), mem func() (uint64, bool)) error {
	if n, ok := fds(); ok {
		if lim, ok := limit(); ok && uint64(n)+spawnFDHeadroom > lim {
			return fmt.Errorf("too many open files to start a WebKit process (%d of %d)", n, lim)
		}
	}
	if m, ok := mem(); ok && m < spawnMinMemory {
		return fmt.Errorf("too little memory to start a WebKit process (%d MB available)", m>>20)
	}
	return nil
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
