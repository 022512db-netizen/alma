//go:build !windows

package herdr

import (
	"context"
	"os/exec"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func listWindowsProcesses(_ map[int]bool) (*Processes, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", windowsPS)
	procAttr(cmd, false)
	out, err := cmd.Output()
	if err != nil && len(out) == 0 {
		return nil, err
	}
	return ParseWindowsProcesses(string(out)), nil
}

func askWindowsPiStart(pid float64) (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	script := "[int64]((Get-Date) - (Get-Process -Id " + jsonx.FormatNumber(pid) + " -ErrorAction Stop).StartTime).TotalMilliseconds"
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
	procAttr(cmd, false)
	b, err := cmd.Output()
	return string(b), err != nil
}
