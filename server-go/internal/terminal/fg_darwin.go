package terminal

import (
	"bytes"

	"golang.org/x/sys/unix"
)

// procName is the short command name of pid (ps -o comm=), or "".
func procName(pid int) string {
	kp, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return ""
	}
	b := kp.Proc.P_comm[:]
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return string(b)
}
