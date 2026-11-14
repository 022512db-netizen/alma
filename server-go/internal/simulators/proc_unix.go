//go:build !windows

package simulators

import (
	"errors"
	"os"
	"os/exec"
	"strconv"
	"syscall"
)

func hideWindow(*exec.Cmd) {}

// terminate is execFile's timeout kill (SIGTERM).
func terminate(p *os.Process) error { return p.Signal(syscall.SIGTERM) }

// alive is process.kill(pid, 0): true, or false unless it fails with EPERM.
// A pid that is not an int32 throws there.
func alive(digits string) bool {
	pid, err := strconv.ParseInt(digits, 10, 32)
	if err != nil {
		return false
	}
	err = syscall.Kill(int(pid), 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// detach is spawn's detached: the emulator leads its own session.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

// signal is process.kill(pid) (SIGTERM), or SIGKILL; it fails as Node's
// does ("kill ESRCH").
func signal(pid int, kill bool) error {
	sig := syscall.SIGTERM
	if kill {
		sig = syscall.SIGKILL
	}
	return killError(syscall.Kill(pid, sig))
}

func killError(err error) error {
	var no syscall.Errno
	if errors.As(err, &no) {
		switch no {
		case syscall.ESRCH:
			return errors.New("kill ESRCH")
		case syscall.EPERM:
			return errors.New("kill EPERM")
		}
	}
	return err
}
