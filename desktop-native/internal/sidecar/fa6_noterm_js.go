package sidecar

import "os/exec"

// fa6NoTerminal: a browser starts no processes.
func fa6NoTerminal(*exec.Cmd) {}
