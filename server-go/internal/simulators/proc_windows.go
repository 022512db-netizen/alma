//go:build windows

package simulators

import (
	"errors"
	"os"
	"os/exec"
	"strconv"
	"syscall"

	"golang.org/x/sys/windows"
)

func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}

func terminate(p *os.Process) error { return p.Kill() }

// alive is process.kill(pid, 0) on Windows: the process opens and has
// not exited (access denied counts, as EPERM).
func alive(digits string) bool {
	pid, err := strconv.ParseInt(digits, 10, 32)
	if err != nil || pid < 0 {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return err == windows.ERROR_ACCESS_DENIED
	}
	defer windows.CloseHandle(h)
	var code uint32
	if windows.GetExitCodeProcess(h, &code) != nil {
		return true
	}
	return code == 259 // STILL_ACTIVE
}

// detach is spawn's detached on Windows: DETACHED_PROCESS |
// CREATE_NEW_PROCESS_GROUP.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x00000008 | 0x00000200}
}

// signal is process.kill(pid) on Windows: TerminateProcess, whichever
// signal; a pid that does not open fails as "kill ESRCH".
func signal(pid int, _ bool) error {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		if err == windows.ERROR_ACCESS_DENIED {
			return errors.New("kill EPERM")
		}
		return errors.New("kill ESRCH")
	}
	defer windows.CloseHandle(h)
	if err := windows.TerminateProcess(h, 1); err != nil {
		return errors.New("kill EPERM")
	}
	return nil
}
