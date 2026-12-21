package herdr

import (
	"os"
	"strconv"
	"strings"
)

// PtyUsage is how many pseudo-terminals the computer has in use and how
// many it can have at once (kernel.pty.nr and kernel.pty.max).
func PtyUsage() (used, max int, ok bool) {
	read := func(name string) (int, bool) {
		b, err := os.ReadFile("/proc/sys/kernel/pty/" + name)
		if err != nil {
			return 0, false
		}
		n, err := strconv.Atoi(strings.TrimSpace(string(b)))
		return n, err == nil
	}
	used, okUsed := read("nr")
	max, okMax := read("max")
	return used, max, okUsed && okMax && max > 0
}
