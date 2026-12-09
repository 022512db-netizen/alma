//go:build windows

package app

import (
	"os/exec"
	"syscall"
)

// edNoConsole keeps a program the editor actions start from opening a
// console window (X: @Xezn_w, a CMD window flashed before VS Code at
// each file link). An editor's command on Windows is a .cmd (code.cmd,
// cursor.cmd) that cmd.exe runs, and Alma, a GUI program, has no console
// to lend it, so Windows made a window for every one. CREATE_NO_WINDOW
// gives cmd.exe a console with no window; a GUI program ignores it.
// HideWindow is left off: it would also hide the editor's own window,
// which takes its first show from STARTUPINFO.
func edNoConsole(cmd *exec.Cmd) {
	const createNoWindow = 0x08000000
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= createNoWindow
}
