//go:build darwin

package nupdate

import "golang.org/x/sys/unix"

// rosettaTranslated reports whether this process runs under Rosetta: an
// Intel build on an Apple-silicon Mac.
func rosettaTranslated() bool {
	v, err := unix.SysctlUint32("sysctl.proc_translated")
	return err == nil && v == 1
}
