//go:build windows

package app

import (
	"os/exec"
	"syscall"
)

// gd1HideConsole keeps the settings helper's Node from flashing a console.
func gd1HideConsole(cmd *exec.Cmd) {
	const createNoWindow = 0x08000000
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow, HideWindow: true}
}
