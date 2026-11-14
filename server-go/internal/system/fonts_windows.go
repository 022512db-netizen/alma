package system

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

// runWindowsShell is child_process.exec(command): cmd.exe /d /s /c "command"
// with the command line passed as is.
func runWindowsShell(ctx context.Context, command string) (string, bool) {
	ctx, cancel := context.WithTimeout(ctx, fontsTimeout)
	defer cancel()
	shell := os.Getenv("ComSpec")
	if shell == "" {
		shell = filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe")
	}
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, shell)
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `"` + shell + `" /d /s /c "` + command + `"`, HideWindow: true}
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return "", false
	}
	return out.String(), true
}
