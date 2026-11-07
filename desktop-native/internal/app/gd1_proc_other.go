//go:build !windows

package app

import "os/exec"

func gd1HideConsole(*exec.Cmd) {}
