package mobilerelay

import (
	"context"
	"crypto/sha1"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime/debug"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// A relay link that ends without a close frame (the relay's side goes away:
// EOF, 1006) must not leave its TCP connection open on our side; every
// reconnect used to leak one (Discord: Shandy1972).
func TestClientClosesSocketOfLinkThatDroppedWithoutCloseFrame(t *testing.T) {
	// coder/websocket's finalizer closes a lost Conn at some GC; the client
	// must not leave it to that (a busy server runs for hours between).
	defer debug.SetGCPercent(debug.SetGCPercent(-1))
	released := make(chan bool, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := sha1.Sum([]byte(r.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
		conn, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " +
			base64.StdEncoding.EncodeToString(h[:]) + "\r\n\r\n")
		_ = rw.Flush()
		// The link carries the register frame, then sits idle, then the
		// relay's half goes away with no close frame: the client reads EOF.
		_, _ = rw.Read(make([]byte, 512))
		time.Sleep(200 * time.Millisecond)
		_ = conn.(*net.TCPConn).CloseWrite()
		_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		_, err = io.Copy(io.Discard, conn)
		// nil is EOF: the client closed its socket. A timeout: it kept it.
		released <- err == nil
	}))
	t.Cleanup(srv.Close)
	startClient(t, ClientConfig{ServerURL: srv.URL, ConnectCode: "c"}, fastTiming)
	select {
	case ok := <-released:
		if !ok {
			t.Fatalf("the client kept the dropped link's socket open")
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("the client never dialed")
	}
}

func TestWSWriterRunWithExitsOnContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	w := newWSWriter()
	done := make(chan struct{})
	go func() {
		w.runWith(ctx, func(context.Context, websocket.MessageType, []byte) error { return nil })
		close(done)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("wsWriter.runWith did not exit after context cancellation")
	}
}
