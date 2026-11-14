//go:build !windows

package tts

import (
	"os/exec"
	"syscall"
)

// prepCmd: execFile's timeout sends SIGTERM (term).
func prepCmd(cmd *exec.Cmd, term bool) {
	if term {
		cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	}
}
