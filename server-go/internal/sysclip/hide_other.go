//go:build !windows

package sysclip

import "os/exec"

func hideWindow(*exec.Cmd) {}
