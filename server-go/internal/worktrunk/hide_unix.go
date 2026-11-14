//go:build !windows

package worktrunk

import "os/exec"

func hideWindow(*exec.Cmd) {}
