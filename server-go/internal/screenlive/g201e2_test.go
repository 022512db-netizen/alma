package screenlive

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestG201e2ParseQuery(t *testing.T) {
	q := func(s string) map[string][]string {
		out := map[string][]string{}
		for _, kv := range strings.Split(s, "&") {
			k, v, _ := strings.Cut(kv, "=")
			out[k] = append(out[k], v)
		}
		return out
	}
	o := ParseQuery(q("display=0&window=12&fit=390x844&ack=1&bin=1"))
	if o.DisplayID == nil || *o.DisplayID != 0 || o.WindowID == nil || *o.WindowID != 12 || o.Fit == nil || o.Fit.W != 390 || o.Fit.H != 844 || !o.Ack || !o.Bin {
		t.Fatalf("%+v", o)
	}
	for _, s := range []string{"display=-1&window=0", "display=1.5&window=-3", "display=x&window=", "display=&fit=10x10&ack=true&bin=2"} {
		o := ParseQuery(q(s))
		if o.DisplayID != nil || o.WindowID != nil || o.Fit != nil || o.Ack || o.Bin {
			t.Fatalf("%s: %+v", s, o)
		}
	}
	// URLSearchParams.get: the first one.
	o = ParseQuery(q("display=3&display=4&window=9007199254740992"))
	if o.DisplayID == nil || *o.DisplayID != 3 || o.WindowID != nil {
		t.Fatalf("%+v", o)
	}
	if o := ParseQuery(nil); o.DisplayID != nil || o.Fit != nil {
		t.Fatalf("%+v", o)
	}
}

func socketRig(t *testing.T) (*Sockets, *httptest.Server) {
	t.Helper()
	t.Setenv("ALMA_USER_DATA_DIR", t.TempDir())
	clock := newFakeClock()
	hub := NewHub(Deps{
		HelperAvailable: func() bool { return false },
		Now:             clock.Now,
		AfterFunc:       clock.AfterFunc,
		ReadFile:        func(string) ([]byte, error) { return nil, errors.New("no such file") },
		RemoveFile:      func(string) error { return nil },
		TempDir:         t.TempDir(),
	})
	k := &Sockets{Hub: hub}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		k.ServeHTTP(w, r, ParseQuery(q), q.Get("revoked") == "1", q.Get("phone") == "1")
	}))
	t.Cleanup(srv.Close)
	return k, srv
}

func dialScreen(t *testing.T, srv *httptest.Server, query string) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+Path+"?"+query, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CloseNow() })
	return c
}

func readMsg(t *testing.T, c *websocket.Conn) (*jsonx.Object, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, b, err := c.Read(ctx)
	if err != nil {
		return nil, err
	}
	v, perr := jsonx.Parse(b)
	if perr != nil {
		t.Fatal(perr)
	}
	o, _ := jsonx.AsObject(v)
	return o, nil
}

func waitLive(t *testing.T, k *Sockets, n int) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if k.Hub.LiveSockets() == n {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("live sockets %d, want %d", k.Hub.LiveSockets(), n)
}

func TestG201e2SocketOpensAndEnds(t *testing.T) {
	k, srv := socketRig(t)
	c := dialScreen(t, srv, "display=1")
	m, err := readMsg(t, c)
	if err != nil {
		t.Fatal(err)
	}
	if m.Val("type") != "status" || m.Val("bound") != false || m.Val("error") != "The Alma Computer Use helper is not available" {
		t.Fatalf("%s", jsonx.MarshalString(m))
	}
	waitLive(t, k, 1)
	ctx := context.Background()
	for _, raw := range []string{"not json", "[1]", `{"type":"viewer_stats","fps":30}`} {
		if err := c.Write(ctx, websocket.MessageText, []byte(raw)); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.Close(websocket.StatusNormalClosure, ""); err != nil {
		t.Fatal(err)
	}
	waitLive(t, k, 0)
}

func TestG201e2SocketRevokedAndPhones(t *testing.T) {
	k, srv := socketRig(t)
	c := dialScreen(t, srv, "revoked=1&phone=1")
	if _, err := readMsg(t, c); websocket.CloseStatus(err) != 4403 {
		t.Fatalf("revoked: %v", err)
	}
	waitLive(t, k, 0)

	desk := dialScreen(t, srv, "")
	phone := dialScreen(t, srv, "phone=1")
	for _, c := range []*websocket.Conn{desk, phone} {
		if _, err := readMsg(t, c); err != nil {
			t.Fatal(err)
		}
	}
	waitLive(t, k, 2)
	k.ClosePhones(4401, "device_revoked")
	if _, err := readMsg(t, phone); websocket.CloseStatus(err) != 4401 {
		t.Fatalf("phone: %v", err)
	}
	waitLive(t, k, 1)
	// The socket leaves the phones once its writes are done.
	n := -1
	for i := 0; i < 200 && n != 0; i++ {
		if i > 0 {
			time.Sleep(10 * time.Millisecond)
		}
		k.mu.Lock()
		n = len(k.phones)
		k.mu.Unlock()
	}
	if n != 0 {
		t.Fatalf("%d phones kept", n)
	}
}

func TestG201e2ConnQueue(t *testing.T) {
	got := make(chan []string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		c := newWSConn(ws)
		c.SendText([]byte(`{"a":1}`))
		c.SendBinary([]byte{1, 2, 3})
		c.closeAfterQueued(4000, "bye")
		c.SendText([]byte("dropped"))
		c.wait()
		if c.Buffered() != 0 {
			got <- []string{"buffered"}
		}
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cl, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cl.CloseNow()
	var seen []string
	for {
		typ, b, err := cl.Read(ctx)
		if err != nil {
			if websocket.CloseStatus(err) != 4000 {
				t.Fatal(err)
			}
			break
		}
		seen = append(seen, typ.String()+":"+string(b))
	}
	if strings.Join(seen, "|") != "MessageText:{\"a\":1}|MessageBinary:\x01\x02\x03" {
		t.Fatalf("%q", seen)
	}
	select {
	case g := <-got:
		t.Fatal(g)
	default:
	}
}
