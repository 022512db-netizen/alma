//go:build windows

package sidecar

import (
	"context"
	"log"
	"os/exec"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// fa6HideConsole starts the server without a console window. The bundled
// Node (runtime\alma-server.exe) is a console program and Alma.exe a GUI
// one with no console to share, so Windows gave the server a console of
// its own: a window titled with its path, open for the app's whole life.
// CREATE_NO_WINDOW gives it a console with no window instead, which the
// shells and tools it runs inherit, so they flash none either.
func fa6HideConsole(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_NO_WINDOW
	cmd.SysProcAttr.HideWindow = true
}

// fa6Contain puts the server in a job object that kills it when the job's
// last handle, this process's, closes. Processes the server starts break
// away (SILENT_BREAKAWAY_OK): a browser or an editor it opens must outlive
// the app, as with Electron; MCP servers and agents end with their stdin.
func fa6Contain(pid int) uintptr {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		log.Printf("alma-server job: %v", err)
		return 0
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE | windows.JOB_OBJECT_LIMIT_SILENT_BREAKAWAY_OK
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		log.Printf("alma-server job limits: %v", err)
		windows.CloseHandle(job)
		return 0
	}
	p, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		windows.CloseHandle(job)
		return 0
	}
	defer windows.CloseHandle(p)
	if err := windows.AssignProcessToJobObject(job, p); err != nil {
		log.Printf("alma-server job: %v", err)
		windows.CloseHandle(job)
		return 0
	}
	return uintptr(job)
}

func fa6TerminateJob(job uintptr) { _ = windows.TerminateJobObject(windows.Handle(job), 0) }

func fa6CloseJob(job uintptr) {
	if job != 0 {
		windows.CloseHandle(windows.Handle(job))
	}
}

// The job object ends a crashed app's server: nothing is left to reap.
func fa6WritePid(port, pid int, name string, owner int)        {}
func fa6NoTerminal(*exec.Cmd)                                  {}
func fa6RemovePid(port int)                                    {}
func fa6PidFile(port int) string                               { return "" }
func fa6ReapOrphan(ctx context.Context, base string, port int) {}

// fa6InJob reports whether the process pid is in a job (tests).
func fa6InJob(pid int) bool {
	p, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(p)
	var in int32
	r, _, _ := fa6IsProcessInJob.Call(uintptr(p), 0, uintptr(unsafe.Pointer(&in)))
	return r != 0 && in != 0
}

var fa6IsProcessInJob = syscall.NewLazyDLL("kernel32.dll").NewProc("IsProcessInJob")
