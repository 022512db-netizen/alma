//go:build contract

package contract

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// POST /api/update/download and /api/update/install are deliberately never
// called: with no native host registered they drive the app's own
// electron-updater (a real download / a quit-and-install). Status and
// check are covered both forwarded to a fake native host and on the
// fallback path.

type ctUpdateHost struct {
	srv   *httptest.Server
	mu    sync.Mutex
	calls []string // "METHOD /path token"
}

func ctStartUpdateHost(t *testing.T, status int, bodies map[string]any) *ctUpdateHost {
	t.Helper()
	h := &ctUpdateHost{}
	h.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		h.calls = append(h.calls, r.Method+" "+r.URL.Path+" "+r.Header.Get("X-Alma-Update-Token"))
		h.mu.Unlock()
		body, ok := bodies[r.URL.Path]
		if !ok {
			w.Write([]byte("not json"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(body)
	}))
	t.Cleanup(h.srv.Close)
	return h
}

func (h *ctUpdateHost) Calls() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.calls...)
}

// ctDropUpdateHost makes sure no native host stays registered: a closed
// host fails the next forward, which unregisters it.
func ctDropUpdateHost(t *testing.T, c *ctClient, h *ctUpdateHost) {
	h.srv.Close()
	c.get("/api/update/status")
}

var appInfoFallbackShape = obj{"name": "string", "version": "string", "autoUpdateSupported": "bool", "autoUpdateStatus": obj{"status": "string"}}

func TestUpdateNativeHostValidation(t *testing.T) {
	c := newClient(t)
	// route: POST /api/update/native-host
	const want = "url and token (16+ characters) are required"
	errContains(t, c.post("/api/update/native-host", map[string]any{}).Want(400), want)
	errContains(t, c.post("/api/update/native-host", map[string]any{"url": "http://127.0.0.1:1", "token": "short"}).Want(400), want)
	errContains(t, c.post("/api/update/native-host", map[string]any{"url": 5, "token": "0123456789abcdef"}).Want(400), want)
	errContains(t, c.post("/api/update/native-host", map[string]any{"url": "not a url", "token": "0123456789abcdef"}).Want(400), "invalid url")
	for _, u := range []string{"https://127.0.0.1:1", "http://example.com", "http://10.0.0.1:80"} {
		errContains(t, c.post("/api/update/native-host", map[string]any{"url": u, "token": "0123456789abcdef"}).Want(400), "the update host must be an http loopback URL")
	}
}

func TestUpdateStatusAndCheckFallback(t *testing.T) {
	c := newClient(t)
	// route: GET /api/update/status
	info := c.get("/api/update/status").Want(200).Obj()
	assertShape(t, "fallback status", info, appInfoFallbackShape)
	// route: POST /api/update/check
	r := c.post("/api/update/check", nil)
	if info["autoUpdateSupported"] == false {
		assertShape(t, "fallback check", r.Want(200).Obj(), obj{"status": "unsupported", "message": "string"})
	} else {
		r.Want(200, 500)
		assertShape(t, "fallback check", r.Obj(), obj{"status": "string"})
	}
}

func TestUpdateForwardedToNativeHost(t *testing.T) {
	c := newClient(t)
	token := "ct-token-" + uniq("x")
	status := map[string]any{"name": "Alma", "version": "9.9.9-ct", "autoUpdateSupported": true, "autoUpdateStatus": map[string]any{"status": "idle"}}
	h := ctStartUpdateHost(t, 200, map[string]any{
		"/status": status,
		"/check":  map[string]any{"status": "update-available", "version": "9.9.10-ct"},
	})
	t.Cleanup(func() { ctDropUpdateHost(t, c, h) })

	// route: POST /api/update/native-host
	assertShape(t, "register", c.post("/api/update/native-host", map[string]any{"url": h.srv.URL + "//", "token": token}).Want(200).Obj(), obj{"success": true})

	// route: GET /api/update/status
	assertShape(t, "forwarded status", c.get("/api/update/status").Want(200).Obj(), obj{"version": "9.9.9-ct", "autoUpdateSupported": true, "autoUpdateStatus": obj{"status": "idle"}})
	// route: POST /api/update/check
	assertShape(t, "forwarded check", c.post("/api/update/check", nil).Want(200).Obj(), obj{"status": "update-available", "version": "9.9.10-ct"})

	calls := h.Calls()
	if len(calls) != 2 || calls[0] != "GET /status "+token || calls[1] != "POST /check "+token {
		t.Fatalf("native host calls %q, want GET /status and POST /check with the token (trailing slashes trimmed)", calls)
	}
}

func TestUpdateNativeHostStatusPassthroughAndDrop(t *testing.T) {
	c := newClient(t)
	token := "ct-token-" + uniq("x")
	// The host's own status code passes through.
	h := ctStartUpdateHost(t, 503, map[string]any{"/status": map[string]any{"status": "error", "message": "ct busy"}})
	t.Cleanup(func() { ctDropUpdateHost(t, c, h) })
	c.post("/api/update/native-host", map[string]any{"url": h.srv.URL, "token": token}).Want(200)
	assertShape(t, "passthrough", c.get("/api/update/status").Want(503).Obj(), obj{"status": "error", "message": "ct busy"})

	// A non-JSON answer drops the host: this and later calls use the fallback.
	c.post("/api/update/check", nil).Want(200, 500)
	n := len(h.Calls())
	assertShape(t, "after drop", c.get("/api/update/status").Want(200).Obj(), appInfoFallbackShape)
	if len(h.Calls()) != n {
		t.Fatalf("a dropped native host was asked again: %q", h.Calls())
	}

	// A host that is not listening is dropped too.
	h2 := ctStartUpdateHost(t, 200, map[string]any{"/status": map[string]any{"version": "x"}})
	c.post("/api/update/native-host", map[string]any{"url": h2.srv.URL, "token": token}).Want(200)
	h2.srv.Close()
	assertShape(t, "closed host", c.get("/api/update/status").Want(200).Obj(), appInfoFallbackShape)
}
