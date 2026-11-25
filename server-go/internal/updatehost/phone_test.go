package updatehost

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/router"
)

// An install a paired phone asked for reaches the native app marked
// SourceHeader: phone; anything else, and every other operation, unmarked.
func TestInstallFromPhoneIsMarked(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	ns := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.URL.Path+" "+r.Header.Get(SourceHeader))
		mu.Unlock()
		w.Write([]byte(`{"status":"installing"}`))
	}))
	defer ns.Close()
	s := &Service{FromPhone: func(r *http.Request) bool { return r.Header.Get("X-Test-Phone") == "1" }}
	reg := router.New("")
	s.Register(reg)
	w, err := do(t, reg, "POST", "/api/update/native-host", `{"url":"`+ns.URL+`","token":"0123456789abcdef"}`, local)
	want(t, w, err, 200, `{"success":true}`)

	send := func(method, path string, phone bool) {
		t.Helper()
		req := httptest.NewRequest(method, path, nil)
		req.RemoteAddr = local
		if phone {
			req.Header.Set("X-Test-Phone", "1")
		}
		rec := httptest.NewRecorder()
		if err := reg.Lookup(req).Handler(rec, req, nil, false); err != nil || rec.Code != 200 {
			t.Fatalf("%s %s: %v %d", method, path, err, rec.Code)
		}
	}
	send("POST", "/api/update/install", false)
	send("POST", "/api/update/install", true)
	send("GET", "/api/update/status", true)

	mu.Lock()
	defer mu.Unlock()
	wantSeen := []string{"/install ", "/install phone", "/status "}
	if len(seen) != len(wantSeen) {
		t.Fatalf("calls %q, want %q", seen, wantSeen)
	}
	for i := range wantSeen {
		if seen[i] != wantSeen[i] {
			t.Fatalf("calls %q, want %q", seen, wantSeen)
		}
	}
}
