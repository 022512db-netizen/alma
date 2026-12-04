package nupdate

import "os/exec"

// The browser build starts no helper processes.
func detach(*exec.Cmd)      {}
func hideConsole(*exec.Cmd) {}
