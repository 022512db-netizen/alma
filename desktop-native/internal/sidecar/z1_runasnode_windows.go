package sidecar

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
)

// z1ExecNode runs node with Alma's standard streams and returns its exit
// status: Windows cannot replace a process.
func z1ExecNode(node string, args []string) int {
	cmd := exec.Command(node, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &exit):
		return exit.ExitCode()
	default:
		fmt.Fprintf(os.Stderr, "Alma: ELECTRON_RUN_AS_NODE: %v\n", err)
		return 1
	}
}
