package capturehost

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

type fake struct {
	mu     sync.Mutex
	node   []string
	bodies []string
	status int
	reply  string
}

func rig(t *testing.T) (*router.Registry, *Service, *fake, *httptest.Server) {
	f := &fake{status: 200, reply: "PNGDATA"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.bodies = append(f.bodies, r.URL.Path+" "+r.Header.Get(TokenHeader)+" "+string(b))
		st, rep := f.status, f.reply
		f.mu.Unlock()
		w.WriteHeader(st)
		_, _ = io.WriteString(w, rep)
	}))
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	s := &Service{
		Node: func(_ context.Context, op, url, token string) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.node = append(f.node, op+" "+url+" "+token)
			return nil
		},
		Now:     func() time.Time { return time.Date(2026, 3, 4, 5, 6, 7, 0, time.Local) },
		TempDir: func() string { return dir },
	}
	reg := router.New("")
	s.Register(reg)
	return reg, s, f, srv
}

func do(t *testing.T, reg *router.Registry, target, body string) (int, string, error) {
	t.Helper()
	req := httptest.NewRequest("POST", target, strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:5555"
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	b, over, err := httpx.ReadBody(req, httpx.BodyLimit)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	err = reg.Lookup(req).Handler(w, req, b, over)
	return w.Code, strings.TrimSpace(w.Body.String()), err
}

func want(t *testing.T, reg *router.Registry, target, body string, status int, out string) {
	t.Helper()
	st, got, err := do(t, reg, target, body)
	if err != nil || st != status || got != out {
		t.Fatalf("%s %s: %v %d %s, want %d %s", target, body, err, st, got, status, out)
	}
}

const tok = "0123456789abcdef"

func TestRegisterAndCapture(t *testing.T) {
	reg, s, f, srv := rig(t)
	want(t, reg, "/api/window-capture", `{}`, 500, `{"error":"Alma main window is not available"}`)
	want(t, reg, "/api/window-capture/native-host", `{"url":"`+srv.URL+`","token":"short"}`, 400, `{"error":"url and token (16+ characters) are required"}`)
	want(t, reg, "/api/window-capture/native-host", `{"url":"`+srv.URL+`//","token":"`+tok+`"}`, 200, `{"success":true}`)
	if f.node[0] != "set "+srv.URL+"// "+tok {
		t.Fatal(f.node)
	}
	want(t, reg, "/api/window-capture", `{"redact":false,"padding":12,"shadow":"no","background":"#fff","output":"rel.png"}`, 200,
		`{"path":"`+esc(filepath.Join(s.TempDir(), "Alma 2026-03-04 at 05.06.07.png"))+`","bytes":7}`)
	if got := f.bodies[0]; got != `/capture `+tok+` {"redact":false,"background":"#fff","padding":12}` {
		t.Fatal(got)
	}
	out := filepath.Join(s.TempDir(), "x.png")
	want(t, reg, "/api/window-capture", `{"output":"`+esc(out)+`"}`, 200, `{"path":"`+esc(out)+`","bytes":7}`)
	if b, _ := os.ReadFile(out); string(b) != "PNGDATA" {
		t.Fatal(string(b))
	}
	missing := filepath.Join(s.TempDir(), "no", "x.png")
	want(t, reg, "/api/window-capture", `{"output":"`+esc(missing)+`"}`, 500, `{"error":"ENOENT: no such file or directory, open '`+esc(missing)+`'"}`)
	want(t, reg, "/api/window-capture", `{"output":"`+esc(s.TempDir())+`"}`, 500, `{"error":"EISDIR: illegal operation on a directory, open '`+esc(s.TempDir())+`'"}`)

	for _, c := range []struct {
		status      int
		reply, want string
	}{
		{500, `{"error":"Screen Recording is off"}`, "Screen Recording is off"},
		{503, `{"error":""}`, "Window capture failed (503)"},
		{502, `not json`, "Window capture failed (502)"},
		{500, "\uFEFF" + `{"error":7}`, "7"},
		{500, `{"error":[]}`, "Window capture failed"},
	} {
		f.mu.Lock()
		f.status, f.reply = c.status, c.reply
		f.mu.Unlock()
		want(t, reg, "/api/window-capture", ``, 500, `{"error":`+jsonx.MarshalString(c.want)+`}`)
	}

	// A host that stops answering is dropped, here and in Node.
	srv.Close()
	want(t, reg, "/api/window-capture", `{}`, 500, `{"error":"Alma main window is not available"}`)
	if got := f.node[len(f.node)-1]; got != "drop "+srv.URL+" "+tok {
		t.Fatal(f.node)
	}
}

func TestNodeOwned(t *testing.T) {
	reg, _, f, _ := rig(t)
	req := httptest.NewRequest("POST", "/api/window-capture/native-host", strings.NewReader(`{}`))
	req.RemoteAddr = "10.0.0.2:1"
	w := httptest.NewRecorder()
	_ = reg.Lookup(req).Handler(w, req, []byte(`{}`), false)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
	// A URL Go does not parse as WHATWG does: Node's, for good.
	if _, _, err := do(t, reg, "/api/window-capture/native-host", `{"url":"http://LOCALHOST:80","token":"`+tok+`"}`); !errors.Is(err, httpx.ErrDefer) {
		t.Fatal(err)
	}
	for _, b := range []string{`{}`, `{"url":"http://127.0.0.1:9","token":"` + tok + `"}`} {
		if _, _, err := do(t, reg, "/api/window-capture", b); !errors.Is(err, httpx.ErrDefer) {
			t.Fatal(b, err)
		}
	}
	if len(f.node) != 0 {
		t.Fatal(f.node)
	}

	// Node refusing the mirror leaves the group to Node too.
	reg2, s2, _, srv2 := rig(t)
	s2.Node = func(context.Context, string, string, string) error { return errors.New("down") }
	if _, _, err := do(t, reg2, "/api/window-capture/native-host", `{"url":"`+srv2.URL+`","token":"`+tok+`"}`); !errors.Is(err, httpx.ErrDefer) {
		t.Fatal(err)
	}
	if _, _, err := do(t, reg2, "/api/window-capture", `{}`); !errors.Is(err, httpx.ErrDefer) {
		t.Fatal(err)
	}
}

func TestTimeout(t *testing.T) {
	block := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-block }))
	defer srv.Close()
	defer close(block)
	s := &Service{Node: func(context.Context, string, string, string) error { return nil }}
	h := &host{url: srv.URL, token: tok}
	ctx, cancel := context.WithTimeoutCause(context.Background(), 50*time.Millisecond, errTimeout)
	defer cancel()
	_, msg, gone := s.call(ctx, h, jsonx.NewObject())
	if gone || msg != "Timed out waiting for the window capture to complete" {
		t.Fatal(msg, gone)
	}
}

func TestNodeMayAccept(t *testing.T) {
	for u, want := range map[string]bool{
		"not a url": false, "https://127.0.0.1:9": false, "http://example.com": false, "http://10.0.0.1:9": false,
		"ftp://localhost": false, "http://": false, "http://[::2]:9": false, "http://[::ffff:127.0.0.1]": false,
		"http://localhost.": false, "http://127.0.0.1.5.6": false, "http://0x7f.1.2": false,
		"http://LOCALHOST:80": true, "http://127.1": true, "http://0x7f000001/": true, "http://017700000001": true,
		"http://u:p@127.0.0.1:9": true, " http://localhost\t:9": true, "http://[0::1]": true, "http://%6cocalhost": true,
		"http:\\\\127.0.0.1": true, "http://2130706433": true, "http://127.0.0.1.": true, "http://4294967296": false,
	} {
		if got := nodeMayAccept(u); got != want {
			t.Errorf("%q: %v", u, got)
		}
	}
}

// esc is s as the inside of a JSON string, so a Windows path keeps its
// backslashes in a hand-written body.
func esc(s string) string {
	b, _ := json.Marshal(s)
	return string(b[1 : len(b)-1])
}
