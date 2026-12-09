//go:build !windows

package herdr

import "os/exec"

// worktreeProcAttr: windowsHide means nothing here.
func worktreeProcAttr(*exec.Cmd) {}
