//go:build !windows

package mobilerelay

import "os/exec"

func hideWindow(*exec.Cmd) {}
