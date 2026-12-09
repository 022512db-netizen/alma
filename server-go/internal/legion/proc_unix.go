//go:build !windows

package legion

import (
	"os"
	"os/exec"
	"syscall"
)

// objectiveCmd is an objective's shell: the login shell, in its own process
// group so a timeout takes what it started too.
func objectiveCmd(cmdline string) *exec.Cmd {
	sh := os.Getenv("SHELL")
	if sh == "" {
		sh = "/bin/sh"
	}
	c := exec.Command(sh, "-lc", cmdline)
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return c
}

// killObjective is process.kill(-pid, 'SIGKILL').
func killObjective(pid int) { _ = syscall.Kill(-pid, syscall.SIGKILL) }
