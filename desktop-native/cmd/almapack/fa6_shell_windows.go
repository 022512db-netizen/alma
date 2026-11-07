//go:build windows

package main

import (
	"os"
	"os/exec"
	"syscall"
)

// fa6Shell runs line in cmd, as mygo runs windows.signCommand.
func fa6Shell(line string) error {
	cmd := exec.Command("cmd")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd /s /c "` + line + `"`}
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}
