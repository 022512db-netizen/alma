//go:build !windows

package workspaces

import "os/exec"

func hideWindow(*exec.Cmd) {}
