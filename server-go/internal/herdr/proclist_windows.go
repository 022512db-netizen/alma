//go:build windows

package herdr

import (
	"strconv"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	// Initial scratch buffer for NtQueryInformationProcess(ProcessCommandLineInformation).
	// Reused across every queried PID in a single snapshot so typical enumerations
	// perform one allocation total.
	winCmdLineInitBytes = 4096
	// UNICODE_STRING.MaximumLength is uint16 (<= 65534 bytes) plus the header.
	// Cap retries at 128 KiB so a pathological returnLength cannot OOM.
	winCmdLineMaxBytes = 128 * 1024
)

// listWindowsProcesses enumerates Windows processes in-process via Win32 / NT
// APIs (CreateToolhelp32Snapshot + GetProcessTimes + NtQueryInformationProcess
// ProcessCommandLineInformation) without spawning powershell.exe or calling
// WMI/CIM (Discord: minori).
func listWindowsProcesses(roots map[int]bool) (*Processes, error) {
	entries, err := snapshotWindowsProcesses()
	if err != nil {
		return nil, err
	}
	// Reuse scratch buffers across all queried PIDs in this snapshot.
	// []uint64 guarantees 8-byte alignment for windows.NTUnicodeString.
	cmdBuf := make([]uint64, winCmdLineInitBytes/8)
	imgBuf := make([]uint16, windows.MAX_LONG_PATH)
	return buildWindowsProcesses(entries, roots, func(pid int, _ string) (float64, string, string) {
		return queryWindowsProcess(uint32(pid), &cmdBuf, imgBuf)
	}), nil
}

func snapshotWindowsProcesses() ([]winProcSnapshotEntry, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snap)

	entries := make([]winProcSnapshotEntry, 0, 256)
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if e.ProcessID == 0 {
			continue
		}
		entries = append(entries, winProcSnapshotEntry{
			PID:  int(e.ProcessID),
			PPID: int(e.ParentProcessID),
			Exe:  windows.UTF16ToString(e.ExeFile[:]),
		})
	}
	return entries, nil
}

func queryWindowsProcess(pid uint32, cmdBuf *[]uint64, imgBuf []uint16) (start float64, cmdLine string, imgPath string) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return 0, "", ""
	}
	defer windows.CloseHandle(h)

	var created, exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &created, &exited, &kernel, &user); err == nil {
		start = filetimeToUnixMilli(created.LowDateTime, created.HighDateTime)
	}

	if cmd, ok := queryProcessCommandLine(h, cmdBuf); ok && cmd != "" {
		return start, cmd, ""
	}

	if len(imgBuf) > 0 {
		n := uint32(len(imgBuf))
		if err := windows.QueryFullProcessImageName(h, 0, &imgBuf[0], &n); err == nil && n > 0 {
			if int(n) > len(imgBuf) {
				n = uint32(len(imgBuf))
			}
			imgPath = windows.UTF16ToString(imgBuf[:n])
		}
	}
	return start, "", imgPath
}

func queryProcessCommandLine(h windows.Handle, buf *[]uint64) (string, bool) {
	for attempt := 0; attempt < 3; attempt++ {
		if len(*buf) == 0 {
			*buf = make([]uint64, winCmdLineInitBytes/8)
		}
		bufBytes := uint32(len(*buf) * 8)
		var retLen uint32
		err := windows.NtQueryInformationProcess(
			h,
			windows.ProcessCommandLineInformation,
			unsafe.Pointer(&(*buf)[0]),
			bufBytes,
			&retLen,
		)
		if err == nil {
			us := (*windows.NTUnicodeString)(unsafe.Pointer(&(*buf)[0]))
			if us.Length == 0 || us.Buffer == nil {
				return "", false
			}
			base := uintptr(unsafe.Pointer(&(*buf)[0]))
			end := base + uintptr(bufBytes)
			ptr := uintptr(unsafe.Pointer(us.Buffer))
			if ptr < base || ptr >= end || uintptr(us.Length) > end-ptr {
				return "", false
			}
			raw := unsafe.Slice((*byte)(unsafe.Pointer(&(*buf)[0])), int(bufBytes))
			off := ptr - base
			return decodeUTF16LE(raw[off : off+uintptr(us.Length)]), true
		}
		if err != windows.STATUS_INFO_LENGTH_MISMATCH &&
			err != windows.STATUS_BUFFER_TOO_SMALL &&
			err != windows.STATUS_BUFFER_OVERFLOW {
			return "", false
		}
		need := retLen
		if need <= bufBytes {
			need = bufBytes * 2
		}
		if need > winCmdLineMaxBytes {
			return "", false
		}
		*buf = make([]uint64, (int(need)+7)/8)
	}
	return "", false
}

// askWindowsPiStart returns how long pid has run in milliseconds via
// OpenProcess + GetProcessTimes instead of spawning PowerShell.
func askWindowsPiStart(pid float64) (string, bool) {
	p := int64(pid)
	if p <= 0 || float64(p) != pid || p > 0xFFFFFFFF {
		return "", true
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(p))
	if err != nil {
		return "", true
	}
	defer windows.CloseHandle(h)

	var created, exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &created, &exited, &kernel, &user); err != nil {
		return "", true
	}
	startMs := filetimeToUnixMilli(created.LowDateTime, created.HighDateTime)
	if startMs <= 0 {
		return "", true
	}
	return strconv.FormatInt(processAgeMs(startMs, float64(time.Now().UnixMilli())), 10), false
}
