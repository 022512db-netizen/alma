package terminal

import (
	"bytes"
	"os"
	"strconv"
)

// procName is node-pty's Linux pty_getproc for pid: /proc/<pid>/cmdline up
// to its first NUL (argv[0]), or "".
func procName(pid int) string {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
	if err != nil {
		return ""
	}
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return string(b)
}
