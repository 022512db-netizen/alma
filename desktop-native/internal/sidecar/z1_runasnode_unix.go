//go:build !windows && !js

package sidecar

import (
	"fmt"
	"os"
	"syscall"
)

// z1ExecNode replaces the process with node: whoever started Alma (an MCP
// client) keeps a direct line to it, its pipes and its signals.
func z1ExecNode(node string, args []string) int {
	err := syscall.Exec(node, append([]string{node}, args...), os.Environ())
	fmt.Fprintf(os.Stderr, "Alma: ELECTRON_RUN_AS_NODE: %v\n", err)
	return 1
}
