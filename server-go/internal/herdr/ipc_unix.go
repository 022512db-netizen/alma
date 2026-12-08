//go:build !windows

package herdr

import (
	"io"
	"net"
	"time"

	"github.com/yetone/alma/server-go/internal/herdrsock"
)

// ipcCall is one JSON-lines call on a unix socket.
func ipcCall(socket, line string, timeout time.Duration) (string, error) {
	ans, _, err := herdrsock.Call(socket, line, timeout)
	return ans, err
}

// ipcDial opens a connection that stays open (an event stream).
func ipcDial(socket string, timeout time.Duration) (io.ReadWriteCloser, error) {
	return net.DialTimeout("unix", socket, timeout)
}

// windowsPipes lists no pipes off Windows.
func windowsPipes() []string { return nil }
