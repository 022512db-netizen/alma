package herdr

import (
	"encoding/binary"
	"strings"
	"unicode/utf16"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// windowsEpochDiffTicks is the number of 100-nanosecond intervals between
// 1601-01-01 00:00:00 UTC (Windows FILETIME epoch) and 1970-01-01 00:00:00 UTC.
const windowsEpochDiffTicks = 116444736000000000

// filetimeToUnixMilli converts a Windows FILETIME (100-ns ticks since
// 1601-01-01 UTC) to Unix milliseconds, matching DateTimeOffset.ToUnixTimeMilliseconds().
// Returns 0 for unset or pre-Unix-epoch timestamps.
func filetimeToUnixMilli(low, high uint32) float64 {
	ticks := uint64(high)<<32 | uint64(low)
	if ticks <= windowsEpochDiffTicks {
		return 0
	}
	return float64((ticks - windowsEpochDiffTicks) / 10_000)
}

// processAgeMs returns how long a process started at startMs has run as of
// nowMs, clamped at 0 to tolerate small system-clock adjustments.
func processAgeMs(startMs, nowMs float64) int64 {
	if startMs <= 0 || nowMs <= startMs {
		return 0
	}
	return int64(nowMs - startMs)
}

// decodeUTF16LE decodes a little-endian UTF-16 byte slice (such as the payload
// of a Windows NT UNICODE_STRING) into a Go string, stopping at the first NUL
// code unit and safely ignoring a trailing odd byte.
func decodeUTF16LE(raw []byte) string {
	n := len(raw) / 2
	if n == 0 {
		return ""
	}
	units := make([]uint16, 0, n)
	for i := 0; i < n; i++ {
		u := binary.LittleEndian.Uint16(raw[i*2 : i*2+2])
		if u == 0 {
			break
		}
		units = append(units, u)
	}
	if len(units) == 0 {
		return ""
	}
	return string(utf16.Decode(units))
}

// quoteWindowsExe formats a fallback executable path or image name as a
// Windows command line token so paths containing spaces stay a single word.
func quoteWindowsExe(exe string) string {
	exe = jsonx.TrimJS(exe)
	if exe == "" {
		return ""
	}
	if strings.ContainsAny(exe, " \t") && !(strings.HasPrefix(exe, `"`) && strings.HasSuffix(exe, `"`)) {
		return `"` + exe + `"`
	}
	return exe
}

// winProcSnapshotEntry is one process row from CreateToolhelp32Snapshot.
type winProcSnapshotEntry struct {
	PID  int
	PPID int
	Exe  string
}

// buildWindowsProcesses turns a CreateToolhelp32Snapshot process list into a
// Processes map, calling query(pid, exe) for per-process start time and command
// line details. When roots is non-empty, only PIDs in roots and their
// descendants are queried (avoiding OpenProcess on unrelated system/user
// processes while still populating PPID for every PID so ancestor walks work).
func buildWindowsProcesses(
	entries []winProcSnapshotEntry,
	roots map[int]bool,
	query func(pid int, exe string) (start float64, cmdLine string, imgPath string),
) *Processes {
	procs := &Processes{By: map[int]ProcessInfo{}}
	if len(entries) == 0 {
		return procs
	}

	var wanted map[int]bool
	if len(roots) > 0 {
		children := make(map[int][]int, len(entries))
		for _, e := range entries {
			if e.PID <= 0 || e.PID == e.PPID {
				continue
			}
			children[e.PPID] = append(children[e.PPID], e.PID)
		}
		wanted = make(map[int]bool, len(roots)*4)
		level := make([]int, 0, len(roots))
		for pid := range roots {
			if pid > 0 && !wanted[pid] {
				wanted[pid] = true
				level = append(level, pid)
			}
		}
		for depth := 0; len(level) > 0 && depth < 32; depth++ {
			var next []int
			for _, pid := range level {
				for _, child := range children[pid] {
					if !wanted[child] {
						wanted[child] = true
						next = append(next, child)
					}
				}
			}
			level = next
		}
	}

	for _, e := range entries {
		if e.PID <= 0 {
			continue
		}
		if wanted != nil && !wanted[e.PID] {
			procs.set(e.PID, ProcessInfo{PPID: e.PPID})
			continue
		}
		var start float64
		var cmdLine, imgPath string
		if query != nil {
			start, cmdLine, imgPath = query(e.PID, e.Exe)
		}
		cmd := jsonx.TrimJS(cmdLine)
		if cmd != "" {
			procs.set(e.PID, ProcessInfo{
				PPID:    e.PPID,
				Start:   start,
				Command: cmd,
				Argv:    WindowsArgv(cmd),
			})
			continue
		}
		fallback := jsonx.TrimJS(imgPath)
		if fallback == "" {
			fallback = jsonx.TrimJS(e.Exe)
		}
		if fallback != "" {
			procs.set(e.PID, ProcessInfo{
				PPID:    e.PPID,
				Start:   start,
				Command: quoteWindowsExe(fallback),
				Argv:    []string{fallback},
			})
			continue
		}
		procs.set(e.PID, ProcessInfo{
			PPID:    e.PPID,
			Start:   start,
			Command: "",
			Argv:    []string{},
		})
	}
	return procs
}
