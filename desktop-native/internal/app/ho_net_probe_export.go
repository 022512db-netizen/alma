//go:build honetprobe

package app

import (
	"context"
	"net"
)

// HoNetProbeProxy starts the remote window's proxy (ho_remote_net.go) over
// dial, which stands in for the host's tunnel (cmd/honetprobe).
func HoNetProbeProxy(dial func(ctx context.Context, addr string) (net.Conn, error)) (int, error) {
	px, err := hoStartNetProxy(dial)
	if err != nil {
		return 0, err
	}
	return px.Port(), nil
}
