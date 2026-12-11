//go:build !windows

package board

import "os/exec"

func hideWindow(*exec.Cmd) {}
