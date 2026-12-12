package server

import "os"

// isExecFile is shellDetector.ts's isExecutableFile on win32: a file
// (statSync(file).isFile()), with no X_OK check there.
func isExecFile(file string) bool {
	fi, err := os.Stat(file)
	return err == nil && fi.Mode().IsRegular()
}
