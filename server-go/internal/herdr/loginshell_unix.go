//go:build !windows

package herdr

import (
	"bytes"
	"context"
	"os/exec"
	"syscall"
	"time"
)

// loginShellRun runs shell detached (its own session, no controlling
// terminal, so an interactive shell is not stopped by SIGTTOU), killed
// with SIGKILL at the timeout.
func loginShellRun(ctx context.Context, shell string, args []string, timeout time.Duration) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, shell, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	// The timeout kills the shell's whole session, and Wait does not hang
	// on a child of it that kept stdout open.
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	var out bytes.Buffer
	cmd.Stdout = &out
	err := cmd.Run()
	return out.String(), err
}
