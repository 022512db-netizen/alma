//go:build !linux

package sidecar

import "os/exec"

// fa6StartTied starts cmd (fa6_tie_linux.go ties it to the app on Linux).
func fa6StartTied(cmd *exec.Cmd, done <-chan struct{}) error { return cmd.Start() }
