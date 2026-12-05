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
		m.ServeHTTP(w, httptest.NewRequest(method, path, nil))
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
