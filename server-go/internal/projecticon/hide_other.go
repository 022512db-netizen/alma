//go:build !windows

package projecticon

import "os/exec"

func hideWindow(*exec.Cmd) {}
