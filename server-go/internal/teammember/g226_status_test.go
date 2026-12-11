package teammember

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func g226State(w *Watcher) string {
	state, lastError, ok := w.ClientState()
	if !ok {
		return "unknown"
	}
	if lastError == nil {
		return state + "|"
	}
	return state + "|" + lastError.(string)
}

// G226: the socket's events set TeamClient's state and lastError.
func TestG226ClientState(t *testing.T) {
	db := routetest.DB(t, schema)
	var mu sync.Mutex
	mode := ""
	h := http.NewServeMux()
	h.HandleFunc("/ws/team", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		m := mode
		mu.Unlock()
		switch m {
		case "503":
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		case "401":
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		switch m {
		case "close":
			_ = c.Close(websocket.StatusGoingAway, "restart")
		case "revoke":
			_ = c.Close(4001, "revoked")
		case "drop":
			_ = c.CloseNow()
		}
	})
	srv := httptest.NewServer(h)
	defer srv.Close()
	join(t, db, srv.URL)
	m, _ := Read(context.Background(), db)
	rec := newRecorder()
	w := New(rec.config(db))
	if got := g226State(w); got != "connecting|" {
		t.Fatalf("at launch %q", got)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	set := func(m string) {
		mu.Lock()
		mode = m
		mu.Unlock()
	}

	set("503")
	w.session(ctx, m)
	if got := g226State(w); got != "connecting|Host responded 503" {
		t.Fatalf("503: %q", got)
	}
	// A clean close after open: reconnecting, no error.
	set("close")
	if w.session(ctx, m) {
		t.Fatal("revoked on 1001")
	}
	if got := g226State(w); got != "connecting|" {
		t.Fatalf("close: %q", got)
	}
	set("401")
	w.session(ctx, m)
	if got := g226State(w); got != "error|"+tokenRejected {
		t.Fatalf("401: %q", got)
	}
	// The next connect() reads connecting, the error kept.
	w.noteConnecting()
	if got := g226State(w); got != "connecting|"+tokenRejected {
		t.Fatalf("reconnect: %q", got)
	}
	// G291: a drop with no close frame under an open socket is ws's close
	// 1006 alone (socketOnError emits no error): reconnecting, the error
	// cleared by the open.
	set("drop")
	w.session(ctx, m)
	if got := g226State(w); got != "connecting|" {
		t.Fatalf("drop: %q", got)
	}
	set("revoke")
	if !w.session(ctx, m) {
		t.Fatal("4001 not revoked")
	}
	if got := g226State(w); got != "error|Membership revoked" {
		t.Fatalf("revoke: %q", got)
	}
	// G291: a refused dial of a LAN address is net.connect's text.
	srv.Close()
	w.session(ctx, m)
	if got, want := g226State(w), "connecting|connect ECONNREFUSED "+strings.TrimPrefix(srv.URL, "http://"); got != want {
		t.Fatalf("refused: %q, want %q", got, want)
	}
}

// G291: the dial errors Go writes as Node does, and those it leaves.
func TestG291DialErrors(t *testing.T) {
	refused := &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}
	unreach := &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.EHOSTUNREACH)}
	win := &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connectex", syscall.Errno(10061))}
	wrapped := fmt.Errorf("failed to WebSocket dial: failed to send handshake request: %w", refused)
	for _, c := range []struct {
		err  error
		host string
		want string
	}{
		{wrapped, "http://10.0.0.5:4567", "connect ECONNREFUSED 10.0.0.5:4567"},
		{unreach, "http://192.168.1.20", "connect EHOSTUNREACH 192.168.1.20:80"},
		{refused, "https://172.16.0.9", "connect ECONNREFUSED 172.16.0.9:443"},
		{win, "http://10.0.0.5:4567", "connect ECONNREFUSED 10.0.0.5:4567"},
		{refused, "http://localhost:4567", ""},             // a name: autoSelectFamily's
		{refused, "https://relay.example.invalid/c/x", ""}, // a proxy agent may dial it
		{refused, "http://[::1]:4567", ""},
		{errors.New("context deadline exceeded"), "http://10.0.0.5:4567", ""},
		{nil, "http://10.0.0.5:4567", ""},
	} {
		if got := connectRefused(c.err, c.host); got != c.want {
			t.Errorf("connectRefused(%v, %s) = %q, want %q", c.err, c.host, got, c.want)
		}
	}
	for _, c := range []struct {
		err  error
		want bool
	}{
		{fmt.Errorf("failed to get reader: failed to read frame header: %w", io.EOF), true},
		{fmt.Errorf("read: %w", io.ErrUnexpectedEOF), true},
		{&net.OpError{Op: "read", Net: "tcp", Err: os.NewSyscallError("read", syscall.ECONNRESET)}, true},
		{errors.New("failed to read frame header: received header with unexpected rsv bits set"), false},
	} {
		if got := socketGone(c.err); got != c.want {
			t.Errorf("socketGone(%v) = %v", c.err, got)
		}
	}
}

// G226: TeamClient.request('GET', path) from Go.
func TestG226Relay(t *testing.T) {
	db := routetest.DB(t, schema)
	h := http.NewServeMux()
	var qmu sync.Mutex
	var gotQ string
	h.HandleFunc("/api/team/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok/=1" || r.Header.Get("Content-Type") != "application/json" {
			http.Error(w, "bad", http.StatusBadRequest)
			return
		}
		switch r.URL.Path {
		case "/api/team/channels":
			w.WriteHeader(201)
			_, _ = w.Write([]byte("\xef\xbb\xbf{\"channels\":[{\"threadId\":\"c1\",\"name\":\"General\",\"n\":1.50}]}"))
		case "/api/team/search":
			qmu.Lock()
			gotQ = r.URL.RawQuery
			qmu.Unlock()
			_, _ = w.Write([]byte(`not json`))
		case "/api/team/channels/x/messages":
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"error":"Channel not found"}`))
		case "/api/team/policy":
			w.WriteHeader(500)
		case "/api/team/members":
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"error":""}`))
		case "/api/team/odd":
			w.WriteHeader(409)
			_, _ = w.Write([]byte(`{"error":{"code":1}}`))
		case "/api/team/bytes":
			_, _ = w.Write([]byte("{\"a\":\"\xff\"}"))
		}
	})
	srv := httptest.NewServer(h)
	defer srv.Close()
	join(t, db, srv.URL)
	m, _ := Read(context.Background(), db)
	w := New(newRecorder().config(db))
	w.noteOpen()
	ctx := context.Background()
	get := func(path string) string {
		t.Helper()
		res, err := w.Relay(ctx, m, path)
		if err != nil {
			return "node"
		}
		if res.Status != 200 {
			return strings.Join([]string{http.StatusText(res.Status), res.Message}, "|")
		}
		return jsonx.MarshalString(res.Data)
	}
	if got := get("/api/team/channels"); got != `{"channels":[{"threadId":"c1","name":"General","n":1.5}]}` {
		t.Fatalf("channels %s", got)
	}
	got := get("/api/team/search?q=%40Ben%20(x)")
	qmu.Lock()
	q := gotQ
	qmu.Unlock()
	if got != `{}` || q != "q=%40Ben%20(x)" {
		t.Fatalf("search %s %q", got, q)
	}
	if got := get("/api/team/channels/x/messages"); got != "Not Found|Channel not found" {
		t.Fatalf("messages %s", got)
	}
	if got := get("/api/team/policy"); got != "Internal Server Error|Host returned 500" {
		t.Fatalf("policy %s", got)
	}
	if got := g226State(w); got != "connected|" {
		t.Fatalf("state %q", got)
	}
	if got := get("/api/team/members"); got != "Unauthorized|Host returned 401" {
		t.Fatalf("members %s", got)
	}
	if got := g226State(w); got != "error|"+tokenRejected {
		t.Fatalf("a 401 is noted: %q", got)
	}
	for _, p := range []string{"/api/team/odd", "/api/team/bytes"} {
		if got := get(p); got != "node" {
			t.Fatalf("%s: %s", p, got)
		}
	}
	srv.Close()
	if _, err := w.Relay(ctx, m, "/api/team/channels"); !errors.Is(err, ErrRelayNode) {
		t.Fatalf("unreachable: %v", err)
	}
}
