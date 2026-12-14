//go:build !js

package herdr

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestRTCCancelNetDialAbortsOnClose(t *testing.T) {
	origDial := rtcNetDialContext
	origTimeout := rtcDialTimeout
	t.Cleanup(func() {
		rtcNetDialContext = origDial
		rtcDialTimeout = origTimeout
	})

	rtcDialTimeout = 30 * time.Second
	entered := make(chan struct{}, 1)
	rtcNetDialContext = func(ctx context.Context, network string, laddr net.Addr, address string) (net.Conn, error) {
		select {
		case entered <- struct{}{}:
		default:
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}

	rn, cancelNet := newRTCCancelNet()
	if rn == nil {
		t.Fatal("newRTCCancelNet returned nil")
	}
	errCh := make(chan error, 1)
	go func() {
		_, err := rn.DialTCP("tcp4", nil, &net.TCPAddr{IP: net.IPv4(198, 51, 100, 1), Port: 3478})
		errCh <- err
	}()

	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("DialTCP never entered rtcNetDialContext")
	}

	start := time.Now()
	cancelNet()

	select {
	case err := <-errCh:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		if d := time.Since(start); d > 500*time.Millisecond {
			t.Fatalf("DialTCP took %s to abort after Close()", d)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("DialTCP stayed blocked after Close()")
	}
}

func TestRTCCancelNetDialTimesOutBounded(t *testing.T) {
	origDial := rtcNetDialContext
	origTimeout := rtcDialTimeout
	t.Cleanup(func() {
		rtcNetDialContext = origDial
		rtcDialTimeout = origTimeout
	})

	rtcDialTimeout = 120 * time.Millisecond
	rtcNetDialContext = func(ctx context.Context, network string, laddr net.Addr, address string) (net.Conn, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}

	rn, cancelNet := newRTCCancelNet()
	defer cancelNet()

	start := time.Now()
	_, err := rn.DialTCP("tcp4", nil, &net.TCPAddr{IP: net.IPv4(198, 51, 100, 1), Port: 3478})
	d := time.Since(start)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded, got %v", err)
	}
	if d < 80*time.Millisecond || d > 2*time.Second {
		t.Fatalf("unexpected dial timeout duration: %s", d)
	}
}

func TestRTCCancelNetResolve(t *testing.T) {
	origLookup := rtcNetLookupIP
	origTimeout := rtcResolveTimeout
	t.Cleanup(func() {
		rtcNetLookupIP = origLookup
		rtcResolveTimeout = origTimeout
	})

	rn, cancelNet := newRTCCancelNet()
	defer cancelNet()

	// Literal IPv4 / IPv6 fast paths and address family checks.
	a4, err := rn.ResolveTCPAddr("tcp4", "198.51.100.1:3478")
	if err != nil || !a4.IP.Equal(net.IPv4(198, 51, 100, 1)) || a4.Port != 3478 {
		t.Fatalf("ResolveTCPAddr tcp4 literal = (%v, %v)", a4, err)
	}
	a6, err := rn.ResolveTCPAddr("tcp6", "[2001:db8::1]:5349")
	if err != nil || !a6.IP.Equal(net.ParseIP("2001:db8::1")) || a6.Port != 5349 {
		t.Fatalf("ResolveTCPAddr tcp6 literal = (%v, %v)", a6, err)
	}
	if _, err := rn.ResolveTCPAddr("tcp4", "[2001:db8::1]:3478"); err == nil {
		t.Fatal("expected error resolving IPv6 literal on tcp4")
	}
	if _, err := rn.ResolveUDPAddr("udp6", "198.51.100.1:3478"); err == nil {
		t.Fatal("expected error resolving IPv4 literal on udp6")
	}

	// Stalled DNS lookup aborts immediately when canceled.
	rtcResolveTimeout = 30 * time.Second
	entered := make(chan struct{}, 1)
	rtcNetLookupIP = func(ctx context.Context, network, host string) ([]net.IP, error) {
		select {
		case entered <- struct{}{}:
		default:
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}

	errCh := make(chan error, 1)
	go func() {
		_, err := rn.ResolveTCPAddr("tcp4", "turn.example.invalid:3478")
		errCh <- err
	}()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("ResolveTCPAddr never entered rtcNetLookupIP")
	}
	start := time.Now()
	cancelNet()
	select {
	case err := <-errCh:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		if d := time.Since(start); d > 500*time.Millisecond {
			t.Fatalf("ResolveTCPAddr took %s to abort", d)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ResolveTCPAddr stayed blocked after Close()")
	}
}

// Reproduces the macOS P0 UI freeze: ScreenLive is playing video over LAN while
// pion/ice's background gatherCandidatesRelay is still stuck in DialTCP to a
// blackholed TURN TCP/TLS server. Closing ScreenLive (which runs on the UI main
// thread in hdtCloseRemote / hdtSweep) must return immediately and abort the
// stalled TURN dials instead of freezing for macOS's 75 s TCP SYN timeout.
func TestRTCScreenCloseDoesNotBlockDuringBlackholedTURNDial(t *testing.T) {
	rtcUseDecoder(t, false)

	origDial := rtcNetDialContext
	origTimeout := rtcDialTimeout
	t.Cleanup(func() {
		rtcNetDialContext = origDial
		rtcDialTimeout = origTimeout
	})

	// Make the dial timeout far longer than our assertion window so the test
	// proves immediate cancellation on Close(), not just a shorter timeout.
	rtcDialTimeout = 30 * time.Second

	var inFlight atomic.Int32
	var started atomic.Int32
	var canceled atomic.Int32
	rtcNetDialContext = func(ctx context.Context, network string, laddr net.Addr, address string) (net.Conn, error) {
		started.Add(1)
		inFlight.Add(1)
		defer inFlight.Add(-1)
		<-ctx.Done()
		canceled.Add(1)
		return nil, ctx.Err()
	}

	h := newRTCFakeHost(t, "/ws/screen", map[string]any{"type": "status", "bound": true, "width": 64, "height": 48})
	origSend := h.video.Send
	h.video.Send = func(msg map[string]any) {
		if msg["type"] == "rtc_offer" {
			msg["iceServers"] = []any{
				map[string]any{
					"urls":       []any{"turn:198.51.100.1:3478?transport=tcp", "turns:198.51.100.1:5349?transport=tcp"},
					"username":   "u",
					"credential": "p",
				},
			}
		}
		origSend(msg)
	}

	l := NewScreenLive(h.backend(), nil, nil)
	closed := false
	defer func() {
		if !closed {
			l.Close()
		}
	}()

	// Wait until LAN video is playing AND TURN TCP/TLS dials are actively blocked.
	rtcWaitFor(t, "video playing over LAN", 10*time.Second, func() bool { return l.State().Video }, h)
	rtcWaitFor(t, "blackholed TURN dials in flight", 5*time.Second, func() bool { return started.Load() >= 2 && inFlight.Load() >= 2 })

	// Closing ScreenLive must not block waiting for the 30 s / 75 s TURN dial.
	start := time.Now()
	l.Close()
	closed = true
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Fatalf("ScreenLive.Close() blocked for %s during blackholed TURN dial", d)
	}

	// Both rtc_stop delivery and TURN dial cancellation happen promptly.
	rtcWaitFor(t, "rtc_stop delivered", 3*time.Second, func() bool { return h.count("rtc_stop") == 1 }, h)
	rtcWaitFor(t, "stalled TURN dials canceled", 2*time.Second, func() bool { return inFlight.Load() == 0 && canceled.Load() >= 2 })
}

// Reproduces the host-side sl_rtcbridge 45-75 s read-loop stall: Z4RTCSend
// created with blackholed TURN TCP/TLS ICE servers must return from Close()
// immediately and cancel the stalled dials.
func TestZ4RTCSendCloseDoesNotBlockDuringBlackholedTURNDial(t *testing.T) {
	if !Z4RTCAvailable() {
		t.Skip("no H.264 encoder available on this host")
	}

	origDial := rtcNetDialContext
	origTimeout := rtcDialTimeout
	t.Cleanup(func() {
		rtcNetDialContext = origDial
		rtcDialTimeout = origTimeout
	})

	rtcDialTimeout = 30 * time.Second
	var inFlight atomic.Int32
	var started atomic.Int32
	rtcNetDialContext = func(ctx context.Context, network string, laddr net.Addr, address string) (net.Conn, error) {
		started.Add(1)
		inFlight.Add(1)
		defer inFlight.Add(-1)
		<-ctx.Done()
		return nil, ctx.Err()
	}

	iceServers := []any{
		map[string]any{
			"urls":       []any{"turn:198.51.100.1:3478?transport=tcp", "turns:198.51.100.1:5349?transport=tcp"},
			"username":   "u",
			"credential": "p",
		},
	}

	s, err := Z4NewRTCSend(iceServers, false, Z4RTCHandlers{})
	if err != nil {
		t.Fatalf("Z4NewRTCSend: %v", err)
	}

	rtcWaitFor(t, "host TURN dials in flight", 5*time.Second, func() bool { return started.Load() >= 2 && inFlight.Load() >= 2 })

	start := time.Now()
	s.Close()
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Fatalf("Z4RTCSend.Close() blocked for %s during blackholed TURN dial", d)
	}

	rtcWaitFor(t, "host TURN dials canceled", 2*time.Second, func() bool { return inFlight.Load() == 0 })
}

func TestLiveSocketCloseDoesNotBlockWhenOutQueueFull(t *testing.T) {
	connected := make(chan struct{}, 1)
	release := make(chan struct{})
	var closeOnce sync.Once
	unblock := func() { closeOnce.Do(func() { close(release) }) }
	defer unblock()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		select {
		case connected <- struct{}{}:
		default:
		}
		// Hold the socket open without reading so a synchronous Close handshake
		// would wait out coder/websocket's 5 s close timeout.
		<-release
		_ = ws.CloseNow()
	}))
	defer srv.Close()

	b := &Backend{HostID: LocalHostID, Base: srv.URL, HTTP: http.DefaultClient}
	sock := newIdleSocket(b, "/ws/screen", func(map[string]any) {}, func() bool { return false })
	ws, err := b.Dial(sock.ctx, "/ws/screen")
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	sock.mu.Lock()
	sock.ws = ws
	sock.mu.Unlock()
	select {
	case <-connected:
	case <-time.After(3 * time.Second):
		t.Fatal("liveSocket did not connect")
	}

	// Fill sock.out to capacity without a draining writer so close() is
	// forced into the fallback close path (which previously blocked up to 5 s
	// in ws.Close(StatusNormalClosure, "")).
	for i := 0; i < cap(sock.out); i++ {
		sock.out <- []byte(`{"type":"ping"}`)
	}

	start := time.Now()
	sock.close()
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Fatalf("liveSocket.close() blocked for %s with full send queue", d)
	}
}
