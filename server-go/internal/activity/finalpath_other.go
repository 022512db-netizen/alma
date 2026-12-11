//go:build !windows

package activity

import "path/filepath"

// realNative is fs.realpathSync.native: realpath(3), which EvalSymlinks
// follows the same links as.
func realNative(p string) (string, error) { return filepath.EvalSymlinks(p) }
