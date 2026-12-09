//go:build windows

package legion

import (
	"os"
	"os/exec"
	"syscall"
)

// objectiveCmd is an objective's shell: cmd.exe /d /s /c "<cmd>".
func objectiveCmd(cmdline string) *exec.Cmd {
	c := exec.Command("cmd.exe")
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd.exe /d /s /c "` + cmdline + `"`}
	return c
}

// killObjective is child.kill('SIGKILL').
func killObjective(pid int) {
	if p, err := os.FindProcess(pid); err == nil {
		_ = p.Kill()
	}
}
