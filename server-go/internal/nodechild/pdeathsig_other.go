//go:build unix && !linux

package nodechild

import "syscall"

// Elsewhere the child's stdin watchdog does it (see watchdog).
func setPdeathsig(*syscall.SysProcAttr) {}
