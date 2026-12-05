package herdr

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The remote screen as a web page: only under this launch's token, never
// cached, its address sent to no one, and its socket beside it allowed.
func TestRemoteScreenPage(t *testing.T) {
	m := NewRemoteHosts(RemoteHostsConfig{})
	host := "0123456789abcdef"
	get := func(method, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, path, nil)
		r.Host, r.RemoteAddr = "127.0.0.1:1", "127.0.0.1:5555"
		m.ServeHTTP(w, r)
		return w
	}
	w := get("GET", RemotePrefix+m.token+"/"+host+"/screen?display=2")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "ws/screen") {
		t.Fatalf("page %d", w.Code)
	}
	for k, v := range map[string]string{"Cache-Control": "no-store", "Referrer-Policy": "no-referrer", "Content-Type": "text/html; charset=utf-8"} {
		if got := w.Header().Get(k); got != v {
			t.Errorf("%s = %q", k, got)
		}
	}
	if w := get("HEAD", RemotePrefix+m.token+"/"+host+"/screen"); w.Code != 200 || w.Body.Len() != 0 {
		t.Errorf("head %d %d", w.Code, w.Body.Len())
	}
	for _, p := range []string{
		RemotePrefix + "wrong/" + host + "/screen",
		RemotePrefix + m.token + "/" + host + "/screen/x",
		RemotePrefix + m.token + "/nothex/screen",
		ChatPrefix + m.token + "/" + host + "/screen",
	} {
		if w := get("GET", p); w.Code == 200 && strings.Contains(w.Body.String(), "<!doctype html>") {
			t.Errorf("served %s", p)
		}
	}
	if w := get("POST", RemotePrefix+m.token+"/"+host+"/screen"); strings.Contains(w.Body.String(), "<!doctype html>") {
		t.Errorf("served a POST")
	}
	// The page's socket: <page dir>/ws/screen.
	if h, rest, ok := m.ParsePath(RemotePrefix + m.token + "/" + host + "/ws/screen?ack=1&display=2"); !ok || h != host || !strings.HasPrefix(rest, "/ws/screen") {
		t.Errorf("socket refused")
	}

	u, err := m.ScreenPageURL(host, 2, 7)
	if err != nil || !strings.HasPrefix(u, "http://127.0.0.1:") || !strings.HasSuffix(u, "/"+host+"/screen?display=2&window=7") {
		t.Fatalf("url %q %v", u, err)
	}
	res, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(b), "<title>Alma · Remote Screen</title>") {
		t.Fatalf("served %d", res.StatusCode)
	}
	if _, err := m.ScreenPageURL("../x", 0, 0); err == nil {
		t.Errorf("bad host")
	}
	if u, _ := m.ScreenPageURL(host, 0, 0); !strings.HasSuffix(u, "/screen") {
		t.Errorf("bare url %q", u)
	}
}

// Only this computer may open it (Discord: Alex): through a reverse proxy
// (a forwarding header or another Host), from another address, or from a
// page on a name rebound to 127.0.0.1, the page and its socket are refused.
func TestRemoteScreenPageThisComputerOnly(t *testing.T) {
	m := NewRemoteHosts(RemoteHostsConfig{})
	path := RemotePrefix + m.token + "/0123456789abcdef/screen"
	try := func(host, remote string, hdr map[string]string) int {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", path, nil)
		r.Host, r.RemoteAddr = host, remote
		for k, v := range hdr {
			r.Header.Set(k, v)
		}
		m.ServeHTTP(w, r)
		return w.Code
	}
	for _, h := range []string{"127.0.0.1:4000", "localhost:4000", "[::1]:4000", "127.0.0.1"} {
		if c := try(h, "127.0.0.1:5555", nil); c != 200 {
			t.Errorf("host %s refused: %d", h, c)
		}
	}
	if c := try("127.0.0.1:4000", "[::1]:5555", nil); c != 200 {
		t.Errorf("::1 refused: %d", c)
	}
	for name, c := range map[string]int{
		"public host":    try("screen.example.com", "127.0.0.1:5555", nil),
		"rebound name":   try("evil.test:4000", "127.0.0.1:5555", nil),
		"lan peer":       try("127.0.0.1:4000", "192.168.1.20:5555", nil),
		"x-forwarded":    try("127.0.0.1:4000", "127.0.0.1:5555", map[string]string{"X-Forwarded-For": "203.0.113.9"}),
		"forwarded":      try("127.0.0.1:4000", "127.0.0.1:5555", map[string]string{"Forwarded": "for=203.0.113.9"}),
		"cloudflare":     try("127.0.0.1:4000", "127.0.0.1:5555", map[string]string{"Cf-Connecting-Ip": "203.0.113.9"}),
		"via":            try("127.0.0.1:4000", "127.0.0.1:5555", map[string]string{"Via": "1.1 nginx"}),
		"real-ip":        try("127.0.0.1:4000", "127.0.0.1:5555", map[string]string{"X-Real-Ip": "203.0.113.9"}),
		"forwarded-host": try("127.0.0.1:4000", "127.0.0.1:5555", map[string]string{"X-Forwarded-Host": "screen.example.com"}),
	} {
		if c != http.StatusForbidden {
			t.Errorf("%s: %d, want 403", name, c)
		}
	}
	// Its socket too.
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", RemotePrefix+m.token+"/0123456789abcdef/ws/screen", nil)
	r.Host, r.RemoteAddr = "127.0.0.1:4000", "127.0.0.1:5555"
	r.Header.Set("Upgrade", "websocket")
	r.Header.Set("X-Forwarded-For", "203.0.113.9")
	m.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Errorf("socket through a proxy: %d", w.Code)
	}
}
