// Package nettunnel is /ws/net-tunnel: a TCP connection out of this
// computer, carried over a WebSocket. A desktop connected to this Alma from
// elsewhere browses through it, so its in-app browser reaches what this
// computer reaches — its LAN and intranet pages too (Discord: _hyvex_a).
//
// The server listens on loopback only, and the relay's responder dials it
// without an Origin header; every browser sends one. So a socket with an
// Origin is refused: no web page this computer opens can use the tunnel.
package nettunnel

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"
)

// Path is the socket's pathname; ?to=host:port names where it goes.
const Path = "/ws/net-tunnel"

// dialTimeout bounds the TCP connect.
const dialTimeout = 15 * time.Second

// Dialer opens the TCP connection; tests replace it.
var Dialer = func(ctx context.Context, addr string) (net.Conn, error) {
	d := net.Dialer{Timeout: dialTimeout, KeepAlive: 30 * time.Second}
	return d.DialContext(ctx, "tcp", addr)
}

// Target validates ?to: a host and a port in 1..65535.
func Target(r *http.Request) (string, bool) {
	to := r.URL.Query().Get("to")
	host, port, err := net.SplitHostPort(to)
	if err != nil || host == "" || strings.ContainsAny(host, "/?#@ ") {
		return "", false
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return "", false
	}
	return net.JoinHostPort(host, port), true
}

// Serve answers one tunnel socket. revoked is the request's device being
// revoked (Server.revoked).
func Serve(w http.ResponseWriter, r *http.Request, revoked bool) {
	if r.Header.Get("Origin") != "" {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	if revoked {
		http.Error(w, "Device revoked", http.StatusForbidden)
		return
	}
	addr, ok := Target(r)
	if !ok {
		http.Error(w, "Bad target", http.StatusBadRequest)
		return
	}
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true, CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		return
	}
	ws.SetReadLimit(4 << 20)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dctx, dcancel := context.WithTimeout(ctx, dialTimeout)
	conn, err := Dialer(dctx, addr)
	dcancel()
	if err != nil {
		// 4502: the far side could not be reached; the reason says why.
		reason := err.Error()
		if len(reason) > 120 {
			reason = reason[:120]
		}
		_ = ws.Close(4502, reason)
		return
	}
	defer conn.Close()
	// The first message tells the client the connection is up.
	if err := ws.Write(ctx, websocket.MessageText, []byte("open")); err != nil {
		_ = ws.CloseNow()
		return
	}
	done := make(chan struct{}, 2)
	go func() { // TCP → socket
		defer func() { done <- struct{}{} }()
		buf := make([]byte, 32<<10)
		for {
			n, err := conn.Read(buf)
			if n > 0 {
				if werr := ws.Write(ctx, websocket.MessageBinary, buf[:n]); werr != nil {
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	go func() { // socket → TCP
		defer func() { done <- struct{}{} }()
		for {
			typ, data, err := ws.Read(ctx)
			if err != nil {
				return
			}
			if typ != websocket.MessageBinary {
				continue
			}
			if _, err := conn.Write(data); err != nil {
				return
			}
		}
	}()
	<-done
	_ = ws.Close(websocket.StatusNormalClosure, "")
	_ = conn.Close()
	cancel()
}
