//go:build windows

package app

import (
	"os/exec"
	"syscall"
)

// gd1HideConsole keeps a helper Node (settings store, Whisper) from opening a console window.
func gd1HideConsole(cmd *exec.Cmd) {
	const createNoWindow = 0x08000000
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow, HideWindow: true}
}
