//go:build windows

package herdr

import "errors"

// killProcessGroup: process.kill of a negative pid throws on Windows, and
// restart.ts ignores it.
func killProcessGroup(int, string) error { return errors.New("no process groups on Windows") }
