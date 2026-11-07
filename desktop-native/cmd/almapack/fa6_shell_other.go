//go:build !windows

package main

import (
	"os"
	"os/exec"
)

// fa6Shell runs line in sh, as mygo runs windows.signCommand.
func fa6Shell(line string) error {
	cmd := exec.Command("sh", "-c", line)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}
