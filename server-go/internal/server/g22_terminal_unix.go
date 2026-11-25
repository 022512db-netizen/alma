//go:build !windows

package server

import (
	"os"

	"golang.org/x/sys/unix"
)

// isExecFile is shellDetector.ts's isExecutableFile: a file (symlinks
// followed) the process may execute.
func isExecFile(file string) bool {
	fi, err := os.Stat(file)
	return err == nil && fi.Mode().IsRegular() && unix.Access(file, unix.X_OK) == nil
}
