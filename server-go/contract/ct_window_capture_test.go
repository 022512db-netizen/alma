//go:build contract

package contract

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeCaptureHost stands in for the native app's loopback capture endpoint.
type fakeCaptureHost struct {
	srv    *httptest.Server
	mu     sync.Mutex
	calls  []fakeCaptureCall
	status int
	reply  []byte
}

type fakeCaptureCall struct {
	path, token string
	body        map[string]any
}

func newFakeCaptureHost(t *testing.T) *fakeCaptureHost {
	h := &fakeCaptureHost{status: 200, reply: []byte("\x89PNG\r\n\x1a\nct-capture")}
	h.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		h.mu.Lock()
		h.calls = append(h.calls, fakeCaptureCall{r.URL.Path, r.Header.Get("X-Alma-Capture-Token"), body})
		status, reply := h.status, h.reply
		h.mu.Unlock()
		if r.URL.Path == "/capture" {
			w.WriteHeader(status)
			_, _ = w.Write(reply)
			return
		}
		w.WriteHeader(204)
	}))
	t.Cleanup(h.srv.Close)
	return h
}

func (h *fakeCaptureHost) callsTo(path string) []fakeCaptureCall {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []fakeCaptureCall
	for _, c := range h.calls {
		if c.path == path {
			out = append(out, c)
		}
	}
	return out
}

func (h *fakeCaptureHost) set(status int, reply []byte) {
	h.mu.Lock()
	h.status, h.reply = status, reply
	h.mu.Unlock()
}

// ctDropCaptureHost unregisters whatever host is registered: a host that does
// not answer is dropped on the next capture, which then falls back to the
// renderer bridge (absent headless).
func ctDropCaptureHost(t *testing.T, c *ctClient) {
	t.Helper()
	c.post("/api/window-capture/native-host", map[string]any{"url": "http://127.0.0.1:1", "token": "ct-dead-host-token-0000"}).Want(200)
	r := c.post("/api/window-capture", map[string]any{}).Want(500)
	if got := str(r.Obj()["error"]); got != "Alma main window is not available" {
		t.Errorf("capture with a dead host error = %q, want the renderer fallback", got)
	}
}

func TestWindowCaptureNativeHostValidation(t *testing.T) {
	c := newClient(t)
	// route: POST /api/window-capture/native-host
	cases := []struct {
		body map[string]any
		err  string
	}{
		{map[string]any{}, "url and token (16+ characters) are required"},
		{map[string]any{"url": "http://127.0.0.1:9"}, "url and token (16+ characters) are required"},
		{map[string]any{"url": "http://127.0.0.1:9", "token": "short"}, "url and token (16+ characters) are required"},
		{map[string]any{"url": 5, "token": "0123456789abcdef"}, "url and token (16+ characters) are required"},
		{map[string]any{"url": "not a url", "token": "0123456789abcdef"}, "invalid url"},
		{map[string]any{"url": "https://127.0.0.1:9", "token": "0123456789abcdef"}, "the capture host must be an http loopback URL"},
		{map[string]any{"url": "http://example.com", "token": "0123456789abcdef"}, "the capture host must be an http loopback URL"},
		{map[string]any{"url": "http://10.0.0.1:9", "token": "0123456789abcdef"}, "the capture host must be an http loopback URL"},
	}
	for _, tc := range cases {
		r := c.post("/api/window-capture/native-host", tc.body).Want(400)
		if got := str(r.Obj()["error"]); got != tc.err {
			t.Errorf("native-host %v error = %q, want %q", tc.body, got, tc.err)
		}
	}
	// (The 403 for a non-loopback caller cannot be produced from loopback.)
}

func TestWindowCaptureViaNativeHost(t *testing.T) {
	c := newClient(t)
	h := newFakeCaptureHost(t)
	token := uniq("ct-capture-token")
	t.Cleanup(func() { ctDropCaptureHost(t, c) })

	// G23: in lazy go mode the host is registered and used with Node idle.
	wakes := func() int {
		b, _ := os.ReadFile(os.Getenv("ALMA_CT_SERVER_LOG"))
		return strings.Count(string(b), "[GoLazy] wake")
	}
	woke := wakes()

	// route: POST /api/window-capture/native-host
	// A trailing slash is trimmed; a new host is sent the keep-awake blockers.
	reg := c.post("/api/window-capture/native-host", map[string]any{"url": h.srv.URL + "/", "token": token}).Want(200).Obj()
	assertShape(t, "register", reg, obj{"success": true})
	eventually(t, 5*time.Second, "keep-awake posted to the new host", func() bool { return len(h.callsTo("/keep-awake")) > 0 })
	ka := h.callsTo("/keep-awake")[0]
	if ka.token != token {
		t.Errorf("keep-awake token = %q", ka.token)
	}
	assertShape(t, "keep-awake body", ka.body, obj{"blockers": obj{}})
	// Registering the same host again does not re-post.
	c.post("/api/window-capture/native-host", map[string]any{"url": h.srv.URL, "token": token}).Want(200)
	time.Sleep(300 * time.Millisecond)
	if n := len(h.callsTo("/keep-awake")); n != 1 {
		t.Errorf("keep-awake posted %d times, want once for an unchanged host", n)
	}

	// route: POST /api/window-capture
	out := filepath.Join(t.TempDir(), "shot.png")
	r := c.post("/api/window-capture", map[string]any{
		"redact": true, "background": "#123456", "padding": 24, "shadow": false, "output": out,
	}).Want(200).Obj()
	want := []byte("\x89PNG\r\n\x1a\nct-capture")
	assertShape(t, "capture", r, obj{"path": out, "bytes": float64(len(want))})
	if got, err := os.ReadFile(out); err != nil || string(got) != string(want) {
		t.Errorf("capture file = %q, %v", got, err)
	}
	caps := h.callsTo("/capture")
	if len(caps) != 1 || caps[0].token != token {
		t.Fatalf("capture calls = %+v", caps)
	}
	assertShape(t, "capture options", caps[0].body, obj{"redact": true, "background": "#123456", "padding": 24.0, "shadow": false})

	// Options of the wrong type are not passed on; a relative output goes to the temp dir.
	r = c.post("/api/window-capture", map[string]any{"redact": "yes", "padding": "8", "output": "rel.png"}).Want(200).Obj()
	p := str(r["path"])
	t.Cleanup(func() { os.Remove(p) })
	if !filepath.IsAbs(p) || filepath.Base(p) == "rel.png" || !strings.HasSuffix(p, ".png") {
		t.Errorf("default capture path = %q, want an absolute temp .png", p)
	}
	if _, err := os.Stat(p); err != nil {
		t.Errorf("default capture file: %v", err)
	}
	caps = h.callsTo("/capture")
	if b := caps[len(caps)-1].body; len(b) != 0 {
		t.Errorf("invalid options forwarded: %v", b)
	}

	// The host's own error message is returned; without one, the status.
	h.set(500, []byte(`{"error":"ct capture refused"}`))
	r = c.post("/api/window-capture", map[string]any{}).Want(500).Obj()
	if r["error"] != "ct capture refused" {
		t.Errorf("host error = %v", r)
	}
	h.set(503, []byte("busy"))
	r = c.post("/api/window-capture", map[string]any{}).Want(500).Obj()
	if r["error"] != "Window capture failed (503)" {
		t.Errorf("host 503 = %v", r)
	}
	// A failing host stays registered (only an unreachable one is dropped).
	h.set(200, want)
	c.post("/api/window-capture", map[string]any{"output": filepath.Join(t.TempDir(), "again.png")}).Want(200)
	if os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_SERVER") == "go" {
		if w := wakes(); w != woke {
			t.Errorf("lazy: %d Node wake(s) for the capture host", w-woke)
		}
	}
}
