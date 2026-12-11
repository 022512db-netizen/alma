package teamhost

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/team"
)

// fakeNode is Node's side: the RT handler and the listener app backend.
type fakeNode struct {
	mu       sync.Mutex
	calls    []string // op[:what]
	presence [][]any
	onPres   func(ids []any)
	backend  *httptest.Server
	secrets  []string
}

func (f *fakeNode) rt(_ context.Context, b *jsonx.Object) (*jsonx.Object, error) {
	op, _ := b.Val("op").(string)
	what, _ := b.Val("what").(string)
	f.mu.Lock()
	if what != "" {
		f.calls = append(f.calls, op+":"+what)
	} else {
		f.calls = append(f.calls, op)
	}
	f.mu.Unlock()
	out := jsonx.NewObject()
	member := func() *jsonx.Object {
		m := jsonx.NewObject()
		m.Set("id", "m1")
		m.Set("name", "Ann")
		return m
	}
	switch op {
	case "auth":
		q, _ := b.Val("query").(string)
		if q == "token=good" {
			out.Set("member", member())
		} else {
			out.Set("member", nil)
		}
	case "presence":
		ids, _ := b.Val("ids").([]any)
		f.mu.Lock()
		f.presence = append(f.presence, ids)
		cb := f.onPres
		f.mu.Unlock()
		if cb != nil {
			cb(ids)
		}
		out.Set("teamName", "Crew")
	case "join":
		f.mu.Lock()
		f.calls[len(f.calls)-1] = "join " + jsonx.MarshalString(b)
		f.mu.Unlock()
		if b.Val("code") == "used" {
			e := jsonx.NewObject()
			e.Set("status", float64(403))
			e.Set("message", "Invite already used")
			out.Set("error", e)
			break
		}
		v := jsonx.NewObject()
		v.Set("token", "tok")
		v.Set("member", member())
		v.Set("teamName", "Crew")
		out.Set("value", v)
	case "me":
		f.mu.Lock()
		f.calls[len(f.calls)-1] = "me " + jsonx.MarshalString(b)
		f.mu.Unlock()
		if b.Val("authorization") != "Bearer good" {
			out.Set("member", nil)
			break
		}
		out.Set("member", member())
		v := jsonx.NewObject()
		v.Set("member", member())
		v.Set("teamName", "Crew")
		out.Set("value", v)
	case "view":
		if what == "name" {
			out.Set("teamName", "<Crew & Co>")
			break
		}
		if b.Val("authorization") != "Bearer good" {
			out.Set("member", nil)
			break
		}
		out.Set("member", member())
		switch what {
		case "me":
			out.Set("teamName", "Crew")
		case "channels":
			out.Set("value", []any{"c1"})
		case "search":
			e := jsonx.NewObject()
			e.Set("status", float64(400))
			e.Set("message", "bad query")
			out.Set("error", e)
		case "file":
			out.Set("value", nil)
		case "policy":
			out.Set("defer", true)
		}
	}
	return out, nil
}

func newFake(t *testing.T) (*fakeNode, *Runtime) {
	t.Helper()
	f := &fakeNode{}
	f.backend = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.secrets = append(f.secrets, r.Header.Get(SecretHeader))
		f.mu.Unlock()
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("X-Backend", r.Method+" "+r.URL.RequestURI())
		w.WriteHeader(418)
		_, _ = w.Write(body)
	}))
	t.Cleanup(f.backend.Close)
	rt := New(Config{RT: f.rt, Secret: "s3cret", ListenHost: "127.0.0.1"})
	t.Cleanup(rt.Close)
	if err := rt.Start(0, strings.TrimPrefix(f.backend.URL, "http://")); err != nil {
		t.Fatal(err)
	}
	return f, rt
}

func get(t *testing.T, rt *Runtime, method, path, auth string, body io.Reader) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(method, "http://"+rt.Addr()+path, body)
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	req.Header.Set(SecretHeader, "forged")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res, string(b)
}

func TestNativeReads(t *testing.T) {
	_, rt := newFake(t)

	res, body := get(t, rt, "GET", "/invite", "", nil)
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "text/html; charset=utf-8" || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("invite: %d %v", res.StatusCode, res.Header)
	}
	if !strings.Contains(body, "<title>Join &lt;Crew &amp; Co&gt; on Alma</title>") || !strings.Contains(body, "You’re invited to &lt;Crew &amp; Co&gt;") {
		t.Fatalf("invite body: %.300s", body)
	}
	if res.Header.Get("Access-Control-Allow-Origin") != "*" || res.Header.Get("X-Powered-By") != "" {
		t.Fatalf("headers: %v", res.Header)
	}

	res, body = get(t, rt, "GET", "/api/team/ping", "", nil)
	if res.StatusCode != 200 || body != `{"ok":true,"team":"<Crew & Co>","version":1}` || res.Header.Get("Content-Type") != "application/json; charset=utf-8" || res.Header.Get("ETag") == "" {
		t.Fatalf("ping: %d %s %v", res.StatusCode, body, res.Header)
	}

	res, body = get(t, rt, "OPTIONS", "/anything", "", nil)
	if res.StatusCode != 204 || body != "" || res.Header.Get("ETag") != `W/"a-bAsFyilMr4Ra1hIU5PyoyFRunpI"` || res.Header.Get("Content-Type") != "" {
		t.Fatalf("options: %d %q %v", res.StatusCode, body, res.Header)
	}

	res, body = get(t, rt, "GET", "/api/team/me", "", nil)
	if res.StatusCode != 401 || body != `{"error":"Unauthorized"}` {
		t.Fatalf("me unauth: %d %s", res.StatusCode, body)
	}
	res, body = get(t, rt, "GET", "/api/team/me", "Bearer good", nil)
	if res.StatusCode != 200 || body != `{"member":{"id":"m1","name":"Ann"},"teamName":"Crew"}` {
		t.Fatalf("me: %d %s", res.StatusCode, body)
	}
	res, body = get(t, rt, "GET", "/api/team/channels", "Bearer good", nil)
	if res.StatusCode != 200 || body != `{"channels":["c1"]}` {
		t.Fatalf("channels: %d %s", res.StatusCode, body)
	}
	res, body = get(t, rt, "GET", "/api/team/search?q=x", "Bearer good", nil)
	if res.StatusCode != 400 || body != `{"error":"bad query"}` {
		t.Fatalf("search: %d %s", res.StatusCode, body)
	}
	res, body = get(t, rt, "GET", "/api/team/files/a.png", "Bearer good", nil)
	if team.FileDeferred(res.Request) {
		// Under ALMA_NODE_FILE_CONDITIONAL with validators files are Node's, so the fake backend answers.
		if res.StatusCode != 418 {
			t.Fatalf("file (deferred): %d %s", res.StatusCode, body)
		}
	} else if res.StatusCode != 404 || body != `{"error":"Not found"}` {
		t.Fatalf("file: %d %s", res.StatusCode, body)
	}
}

func TestProxyToNode(t *testing.T) {
	f, rt := newFake(t)
	res, body := get(t, rt, "POST", "/api/team/join?x=1", "", strings.NewReader(`{"code":"c"}`))
	if res.StatusCode != 418 || body != `{"code":"c"}` || res.Header.Get("X-Backend") != "POST /api/team/join?x=1" {
		t.Fatalf("join: %d %s %v", res.StatusCode, body, res.Header)
	}
	// A deferred view and a body-carrying GET go to Node too.
	if res, _ := get(t, rt, "GET", "/api/team/policy", "Bearer good", nil); res.StatusCode != 418 {
		t.Fatalf("policy defer: %d", res.StatusCode)
	}
	if res, _ := get(t, rt, "GET", "/api/team/ping", "", strings.NewReader("x")); res.StatusCode != 418 {
		t.Fatalf("ping with body: %d", res.StatusCode)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, s := range f.secrets {
		if s != "s3cret" {
			t.Fatalf("backend saw secret %q", s)
		}
	}
}

func rawUpgrade(t *testing.T, addr, target string) string {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	_, _ = io.WriteString(c, "GET "+target+" HTTP/1.1\r\nHost: x\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n\r\n")
	b, _ := io.ReadAll(bufio.NewReader(c))
	return string(b)
}

func TestWSRejects(t *testing.T) {
	_, rt := newFake(t)
	if got := rawUpgrade(t, rt.Addr(), "/ws/other?token=good"); got != "" {
		t.Fatalf("wrong path: %q", got)
	}
	if got := rawUpgrade(t, rt.Addr(), "/ws/team?token=bad"); got != "HTTP/1.1 401 Unauthorized\r\n\r\n" {
		t.Fatalf("bad token: %q", got)
	}
}

func TestWSPathname(t *testing.T) {
	for in, want := range map[string]string{
		"/ws/team": "/ws/team", "/ws/./team": "/ws/team", "/x/../ws/team": "/ws/team",
		"/ws/%2E/team": "/ws/team", "/ws\\team": "/ws/team", "/ws/team/": "/ws/team/", "/ws/%74eam": "/ws/%74eam",
		"/ws/team/.": "/ws/team/", "/../ws/team": "/ws/team",
	} {
		r := &http.Request{RequestURI: in + "?token=1"}
		if got := wsPathname(r); got != want {
			t.Errorf("%s: got %s want %s", in, got, want)
		}
	}
}

func dialMember(t *testing.T, rt *Runtime) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws://"+rt.Addr()+"/ws/team?token=good", nil)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func read(t *testing.T, c *websocket.Conn) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, b, err := c.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func closeCode(t *testing.T, c *websocket.Conn) (websocket.StatusCode, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		_, _, err := c.Read(ctx)
		if err != nil {
			var ce websocket.CloseError
			if ok := asClose(err, &ce); ok {
				return ce.Code, ce.Reason
			}
			t.Fatalf("read: %v", err)
		}
	}
}

func asClose(err error, ce *websocket.CloseError) bool { return errors.As(err, ce) }

func TestWSPresenceHelloBroadcast(t *testing.T) {
	f, rt := newFake(t)
	// Node's membersChanged broadcast reaches the new socket before the
	// hello: the presence answer comes after Node's broadcast was flushed.
	f.onPres = func(ids []any) {
		if l := rt.listener(); l != nil {
			l.broadcast([]byte(`{"type":"team_members"}`), nil)
		}
	}
	c := dialMember(t, rt)
	defer c.CloseNow()
	if got := read(t, c); got != `{"type":"team_members"}` {
		t.Fatalf("first frame: %s", got)
	}
	if got := read(t, c); got != `{"type":"team_hello","data":{"member":{"id":"m1","name":"Ann"},"teamName":"Crew"},"team":true}` {
		t.Fatalf("hello: %s", got)
	}
	f.mu.Lock()
	f.onPres = nil
	f.mu.Unlock()
	if ids := rt.listener().memberIDs(); len(ids) != 1 || ids[0] != "m1" {
		t.Fatalf("ids: %v", ids)
	}

	rt.listener().broadcast([]byte(`x`), nil)
	if got := read(t, c); got != "x" {
		t.Fatalf("broadcast: %s", got)
	}
	rt.listener().broadcast([]byte(`y`), map[string]bool{"m1": true})
	if code, reason := closeCode(t, c); code != 4001 || reason != "revoked" {
		t.Fatalf("revoke close: %d %q", code, reason)
	}
	// Closing reports presence again, now empty.
	deadline := time.Now().Add(5 * time.Second)
	for {
		f.mu.Lock()
		n := len(f.presence)
		last := []any{"?"}
		if n > 0 {
			last = f.presence[n-1]
		}
		f.mu.Unlock()
		if n >= 2 && len(last) == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("presence: %v", f.presence)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestStopClosesMembers(t *testing.T) {
	_, rt := newFake(t)
	c := dialMember(t, rt)
	defer c.CloseNow()
	_ = read(t, c) // hello
	rt.Stop()
	if code, reason := closeCode(t, c); code != 1001 || reason != "host stopping" {
		t.Fatalf("stop close: %d %q", code, reason)
	}
	if rt.Addr() != "" {
		t.Fatal("still listening")
	}
}

func TestServeNode(t *testing.T) {
	f, rt := newFake(t)
	c := dialMember(t, rt)
	defer c.CloseNow()
	_ = read(t, c)
	do := func(body string) string {
		w := httptest.NewRecorder()
		rt.ServeNode(w, httptest.NewRequest("POST", NodeBridgePath, strings.NewReader(body)))
		return w.Body.String()
	}
	if got := do(`{"op":"status"}`); got != `{"relay":{"state":"stopped","lastError":null,"connectedAt":null,"activeTunnels":0,"lastPhoneActivityAt":null},"ids":["m1"]}` {
		t.Fatalf("status: %s", got)
	}
	do(`{"op":"broadcast","raw":"hi","revoke":[]}`)
	if got := read(t, c); got != "hi" {
		t.Fatalf("broadcast: %s", got)
	}
	do(`{"op":"disconnect","memberId":"m1"}`)
	if code, _ := closeCode(t, c); code != 4001 {
		t.Fatalf("disconnect: %d", code)
	}
	if got := do(`{"op":"start","port":0,"backend":"` + strings.TrimPrefix(f.backend.URL, "http://") + `"}`); !strings.HasPrefix(got, `{"ok":true,`) {
		t.Fatalf("start: %s", got)
	}
	if !bytes.Contains([]byte(do(`{"op":"stop"}`)), []byte(`"ids":[]`)) {
		t.Fatal("stop")
	}
}

func postJSON(t *testing.T, rt *Runtime, path, auth, body string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest("POST", "http://"+rt.Addr()+path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res, string(b)
}

func TestNativeWrites(t *testing.T) {
	f, rt := newFake(t)
	last := func() string {
		f.mu.Lock()
		defer f.mu.Unlock()
		if len(f.calls) == 0 {
			return ""
		}
		return f.calls[len(f.calls)-1]
	}
	for _, c := range []struct{ body, status, want string }{
		{``, "400", `{"error":"code required"}`},
		{`{"code":""}`, "400", `{"error":"code required"}`},
		{`{"code":7}`, "400", `{"error":"code required"}`},
		{`{"code":"used"}`, "403", `{"error":"Invite already used"}`},
		{`{"code":"c","name":"Ann","avatar":null}`, "200", `{"token":"tok","member":{"id":"m1","name":"Ann"},"teamName":"Crew"}`},
	} {
		res, body := postJSON(t, rt, "/api/team/join", "", c.body)
		if res.Status[:3] != c.status || body != c.want || res.Header.Get("Access-Control-Allow-Origin") != "*" {
			t.Fatalf("join %s: %d %s", c.body, res.StatusCode, body)
		}
	}
	if got := last(); got != `join {"op":"join","code":"c","name":"Ann","avatar":null}` {
		t.Fatal(got)
	}

	res, body := postJSON(t, rt, "/api/team/me", "", `{"name":"x"}`)
	if res.StatusCode != 401 || body != `{"error":"Unauthorized"}` {
		t.Fatalf("me unauth: %d %s", res.StatusCode, body)
	}
	res, body = postJSON(t, rt, "/api/team/me", "Bearer good", `{"name":"  Ann B  ","avatar":"data:x"}`)
	if res.StatusCode != 200 || body != `{"member":{"id":"m1","name":"Ann"},"teamName":"Crew"}` {
		t.Fatalf("me: %d %s", res.StatusCode, body)
	}
	if got := last(); got != `me {"op":"me","authorization":"Bearer good","name":"Ann B","avatar":"data:x"}` {
		t.Fatal(got)
	}
	res, _ = postJSON(t, rt, "/api/team/me", "Bearer good", `{"name":" "}`)
	if got := last(); res.StatusCode != 200 || got != `me {"op":"me","authorization":"Bearer good"}` {
		t.Fatal(res.StatusCode, got)
	}

	// Bodies express.json would refuse or read differently are Node's.
	for _, body := range []string{`[1]`, `{bad`, `{"code":"` + strings.Repeat("a", 256*1024) + `"}`} {
		res, _ := postJSON(t, rt, "/api/team/join", "", body)
		if res.StatusCode != 418 {
			t.Fatalf("join %.20s: %d", body, res.StatusCode)
		}
	}
}
