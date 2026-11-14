package updatehost

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/router"
)

func do(t *testing.T, reg *router.Registry, method, target, body, remote string) (*httptest.ResponseRecorder, error) {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.RemoteAddr = remote
	rt := reg.Lookup(req)
	if rt == nil {
		t.Fatalf("no route %s %s", method, target)
	}
	b, over, _ := httpx.ReadBody(req, httpx.BodyLimit)
	w := httptest.NewRecorder()
	return w, rt.Handler(w, req, b, over)
}

const local = "127.0.0.1:5555"

func want(t *testing.T, w *httptest.ResponseRecorder, err error, status int, body string) {
	t.Helper()
	if err != nil || w.Code != status || w.Body.String() != body {
		t.Fatalf("got %v %d %s, want %d %s", err, w.Code, w.Body, status, body)
	}
}

type fakeHost struct {
	mu     sync.Mutex
	calls  []string
	status int
	body   string
	delay  time.Duration
}

func (f *fakeHost) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.calls = append(f.calls, r.Method+" "+r.URL.Path+" "+r.Header.Get(TokenHeader))
	status, body, delay := f.status, f.body, f.delay
	f.mu.Unlock()
	time.Sleep(delay)
	w.WriteHeader(status)
	w.Write([]byte(body))
}

// set changes the answer under the lock: a timed-out request may still be
// in ServeHTTP when the test moves on.
func (f *fakeHost) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

func (f *fakeHost) callList() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func TestUpdateHost(t *testing.T) {
	fh := &fakeHost{status: 200, body: `{"version":"1.0","b":[1,2.50]}`}
	ns := httptest.NewServer(fh)
	defer ns.Close()
	s := &Service{}
	reg := router.New("")
	s.Register(reg)
	token := "0123456789abcdef"

	// No host: Node's auto-updater.
	if _, err := do(t, reg, "GET", "/api/update/status", "", local); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("no host: %v", err)
	}

	w, err := do(t, reg, "POST", "/api/update/native-host", `{"url":"`+ns.URL+`","token":"`+token+`"}`, "192.168.1.2:1")
	want(t, w, err, 403, `{"error":"loopback only"}`)
	for _, body := range []string{`{}`, `{"url":"http://127.0.0.1:1","token":"short"}`, `{"url":5,"token":"` + token + `"}`, `{"url":"http://127.0.0.1:1","token":"ééééééééééééééé"}`} {
		w, err := do(t, reg, "POST", "/api/update/native-host", body, local)
		want(t, w, err, 400, `{"error":"url and token (16+ characters) are required"}`)
	}

	w, err = do(t, reg, "POST", "/api/update/native-host", `{"url":"`+ns.URL+`//","token":"`+token+`"}`, "[::1]:9")
	want(t, w, err, 200, `{"success":true}`)
	if s.host.url != ns.URL {
		t.Fatalf("trailing slashes kept: %q", s.host.url)
	}

	w, err = do(t, reg, "GET", "/api/update/status", "", local)
	want(t, w, err, 200, `{"version":"1.0","b":[1,2.5]}`)
	fh.set(func() { fh.status, fh.body = 503, `{"status":"error","message":"busy"}` })
	w, err = do(t, reg, "POST", "/api/update/check", "", local)
	want(t, w, err, 503, `{"status":"error","message":"busy"}`)
	if got := strings.Join(fh.callList(), "|"); got != "GET /status "+token+"|POST /check "+token {
		t.Fatalf("calls %s", got)
	}

	// Timeouts keep the host.
	timeouts["install"] = 50 * time.Millisecond
	defer func() { timeouts["install"] = 10 * time.Second }()
	fh.set(func() { fh.status, fh.body, fh.delay = 200, `{}`, 300*time.Millisecond })
	w, err = do(t, reg, "POST", "/api/update/install", "", local)
	want(t, w, err, 504, `{"status":"error","message":"Update host timed out"}`)
	if s.host == nil {
		t.Fatal("timeout dropped the host")
	}
	fh.set(func() { fh.delay = 0 })

	// A body that is not JSON drops the host; Node answers.
	fh.set(func() { fh.body = "not json" })
	if _, err := do(t, reg, "POST", "/api/update/download", "", local); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("non-JSON: %v", err)
	}
	if s.host != nil {
		t.Fatal("non-JSON kept the host")
	}

	// A closed host drops it too.
	do(t, reg, "POST", "/api/update/native-host", `{"url":"`+ns.URL+`","token":"`+token+`"}`, local)
	ns.Close()
	if _, err := do(t, reg, "GET", "/api/update/status", "", local); !errors.Is(err, httpx.ErrDefer) || s.host != nil {
		t.Fatalf("closed host: %v %v", err, s.host)
	}

	// An unusual URL goes to Node, and with it the group.
	if _, err := do(t, reg, "POST", "/api/update/native-host", `{"url":"HTTP://LOCALHOST:1","token":"`+token+`"}`, local); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("odd url: %v", err)
	}
	if _, err := do(t, reg, "POST", "/api/update/native-host", `{"url":"http://127.0.0.1:1","token":"`+token+`"}`, local); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("after Node took a registration: %v", err)
	}
}

func TestDownloadTimeoutBody(t *testing.T) {
	ns := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { time.Sleep(300 * time.Millisecond) }))
	defer ns.Close()
	s := &Service{}
	reg := router.New("")
	s.Register(reg)
	do(t, reg, "POST", "/api/update/native-host", `{"url":"`+ns.URL+`","token":"0123456789abcdef"}`, local)
	timeouts["download"] = 50 * time.Millisecond
	defer func() { timeouts["download"] = 60 * time.Minute }()
	w, err := do(t, reg, "POST", "/api/update/download", "", local)
	want(t, w, err, 504, `{"success":false,"error":"Update host timed out"}`)
}
