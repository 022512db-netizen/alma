//go:build !windows

package herdr

import (
	"time"

	"github.com/yetone/alma/server-go/internal/herdrsock"
)

// ipcCall is one JSON-lines call on a unix socket.
func ipcCall(socket, line string, timeout time.Duration) (string, error) {
	ans, _, err := herdrsock.Call(socket, line, timeout)
	return ans, err
}

// windowsPipes lists no pipes off Windows.
func windowsPipes() []string { return nil }
