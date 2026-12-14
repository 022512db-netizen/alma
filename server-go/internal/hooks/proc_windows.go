//go:build windows

package hooks

import (
	"os"
	"os/exec"
)

func isolateHookProc(*exec.Cmd) {}

func terminateHookProc(p *os.Process) error {
	if p == nil {
		return nil
	}
	return p.Kill()
}

func killHookProc(p *os.Process) {
	if p != nil {
		_ = p.Kill()
	}
}
