//go:build !windows

package workspaces

import (
	"os/exec"
	"syscall"
)

// shellCommand is spawn(line, {shell: true}): /bin/sh -c line.
func shellCommand(line string) *exec.Cmd { return exec.Command("/bin/sh", "-c", line) }

// setProcessGroup is {detached: true}: the server leads its own group, so
// a stop reaches what it spawned.
func setProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// killGroup is process.kill(-pid, 'SIGTERM').
func killGroup(pid int) { _ = syscall.Kill(-pid, syscall.SIGTERM) }
