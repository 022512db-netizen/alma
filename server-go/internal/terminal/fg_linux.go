package terminal

import (
	"os"
	"strconv"
	"strings"
)

// procName is the short command name of pid (/proc/<pid>/comm), or "".
func procName(pid int) string {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/comm")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}
