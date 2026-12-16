package herdr

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// TestRemoteSilentHostRecoversOnQuickRetry verifies that a host briefly silent
// on the first relay dial (e.g. mid-reconnect across a NAT blip or wake)
// succeeds on the single quick retry instead of returning an immediate 502.
func TestRemoteSilentHostRecoversOnQuickRetry(t *testing.T) {
	rmtShorten(t)
	savedSilentRetry := rmtSilentRetry
	rmtSilentRetry = 20 * time.Millisecond
	defer func() { rmtSilentRetry = savedSilentRetry }()

	code := strings.Repeat("f", 43)
	const id = "0123456789abcd0f"
	relay := newRmtFake(t, code)
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if n == 1 {
			// First dial: open WebSocket but stay silent so RemoteClient hits HelloTimeout.
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			for {
				if _, _, err := conn.Read(r.Context()); err != nil {
					return
				}
			}
		}
		relay.serve(w, r)
	}))
	defer srv.Close()

	origSrv := relay.srv
	relay.srv = srv
	defer func() { relay.srv = origSrv }()

	m := rmtHostsFor(t, relay, id, false, nil)
	if err := m.Connect(id); err != nil {
		t.Fatalf("expected recovery on quick silent retry, got: %v", err)
	}
	st := rmtWaitStatus(t, m, id, func(s TunnelStatus) bool { return s.State == TunnelReady })
	if st.Route != "relay" {
		t.Fatalf("route = %q, want relay", st.Route)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("relay dials = %d, want 2", got)
	}
}

// TestRemoteTailnetSilentRacedRelayRetriesOnce verifies that when a tailnet
// handshake fails and the raced relay got RemoteHostSilentError, dial() still
// performs the single quick relay retry (recovering if the host answers, and
// capping at 2 relay attempts if the host stays silent).
func TestRemoteTailnetSilentRacedRelayRetriesOnce(t *testing.T) {
	rmtShorten(t)
	savedSilentRetry := rmtSilentRetry
	rmtSilentRetry = 20 * time.Millisecond
	defer func() { rmtSilentRetry = savedSilentRetry }()

	// Tailnet server that accepts TCP but closes without answering the handshake.
	deadTailnet := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer deadTailnet.Close()
	port := deadTailnet.Listener.Addr().String()
	port = port[strings.LastIndex(port, ":")+1:]
	lan := `{"port":` + port + `,"hosts":["192.0.2.1"],"tailnet":["127.0.0.1"]}`

	t.Run("recovers on relay retry after raced silent error", func(t *testing.T) {
		code := strings.Repeat("g", 43)
		const id = "0123456789abcd10"
		relay := newRmtFake(t, code)
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if calls.Add(1) == 1 {
				conn, err := websocket.Accept(w, r, nil)
				if err != nil {
					return
				}
				for {
					if _, _, err := conn.Read(r.Context()); err != nil {
						return
					}
				}
			}
			relay.serve(w, r)
		}))
		defer srv.Close()
		origSrv := relay.srv
		relay.srv = srv
		defer func() { relay.srv = origSrv }()

		m := rmtHostsFor(t, relay, id, true, func(c RemoteLan, _ time.Duration) string {
			if len(c.Tailnet) > 0 {
				return c.Tailnet[0]
			}
			return ""
		})
		file := `{"` + RemoteCandidateKey(code) + `":` + lan + `}`
		if err := os.WriteFile(filepath.Join(m.cfg.DataDir, rmtLanFile), []byte(file), 0o600); err != nil {
			t.Fatal(err)
		}

		if err := m.Connect(id); err != nil {
			t.Fatalf("expected recovery via relay retry, got: %v", err)
		}
		st := rmtWaitStatus(t, m, id, func(s TunnelStatus) bool { return s.State == TunnelReady })
		if st.Route != "relay" {
			t.Fatalf("route = %q, want relay", st.Route)
		}
		if got := calls.Load(); got != 2 {
			t.Fatalf("relay dials = %d, want 2 (1 raced + 1 retry)", got)
		}
	})

	t.Run("stops after 1 retry when host stays silent", func(t *testing.T) {
		code := strings.Repeat("h", 43)
		const id = "0123456789abcd11"
		relay := newRmtFake(t, code)
		relay.mu.Lock()
		relay.silent = true
		relay.mu.Unlock()

		m := rmtHostsFor(t, relay, id, true, func(c RemoteLan, _ time.Duration) string {
			if len(c.Tailnet) > 0 {
				return c.Tailnet[0]
			}
			return ""
		})
		file := `{"` + RemoteCandidateKey(code) + `":` + lan + `}`
		if err := os.WriteFile(filepath.Join(m.cfg.DataDir, rmtLanFile), []byte(file), 0o600); err != nil {
			t.Fatal(err)
		}

		tun, err := m.tunnelFor(id)
		if err != nil {
			t.Fatal(err)
		}
		err = tun.Connect()
		if err == nil || err.Error() != RemoteHostSilentError {
			t.Fatalf("err = %v, want %q", err, RemoteHostSilentError)
		}
		if n := len(relay.dialled()); n != 2 {
			t.Fatalf("relay dials = %d, want 2 (1 raced + 1 retry)", n)
		}
	})
}
