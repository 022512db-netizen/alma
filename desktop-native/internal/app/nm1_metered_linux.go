//go:build linux

package app

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

// nm1MeteredNow is NetworkManager's Metered (NMMetered): yes (1), or
// guess-yes (3), as for a phone's hotspot. No NetworkManager: unmetered.
func nm1MeteredNow() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "busctl", "--system", "get-property", "org.freedesktop.NetworkManager",
		"/org/freedesktop/NetworkManager", "org.freedesktop.NetworkManager", "Metered").Output()
	if err != nil {
		return false
	}
	return nm1MeteredValue(string(out))
}

// nm1MeteredValue reads busctl's "u 3".
func nm1MeteredValue(s string) bool {
	f := strings.Fields(s)
	return len(f) == 2 && f[0] == "u" && (f[1] == "1" || f[1] == "3")
}
