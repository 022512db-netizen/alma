//go:build !windows

package app

import "os/exec"

func edNoConsole(*exec.Cmd) {}
