//go:build !windows

package feishubridge

import (
	"os/exec"
	"syscall"
)

// isolateConsumer puts lark-cli in its own session so it cannot signal
// alma-server's process group (X: @shenggxhz).
func isolateConsumer(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
