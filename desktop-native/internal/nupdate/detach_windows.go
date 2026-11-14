//go:build windows

package nupdate

import (
	"os/exec"
	"syscall"
)

// detach starts the helper without a console, outside the app's process
// group, so it outlives the app.
func detach(cmd *exec.Cmd) {
	const createNewProcessGroup, detachedProcess, createNoWindow = 0x00000200, 0x00000008, 0x08000000
	// k2: not detachedProcess: powershell.exe without a console exits at
	// once without running the script (seen on Windows 11); a hidden
	// console (createNoWindow) is what it needs.
	_ = detachedProcess
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNewProcessGroup | createNoWindow, HideWindow: true}
}

// hideConsole runs a short-lived console helper (powershell.exe checking
// a signature) with no console window: from a GUI app, Windows otherwise
// opens one, and Windows 11 shows it as a Terminal tab that flashes up.
func hideConsole(cmd *exec.Cmd) {
	const createNoWindow = 0x08000000
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow, HideWindow: true}
}
