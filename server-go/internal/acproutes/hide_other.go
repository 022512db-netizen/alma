//go:build !windows

package acproutes

import "os/exec"

func hideWindow(*exec.Cmd) {}
