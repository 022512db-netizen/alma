package httpx

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestETagMatchesExpress(t *testing.T) {
	// require('etag')(body, {weak:true}) for '{"a":1}' and ''.
	if got := ETag([]byte(`{"a":1}`)); got != `W/"7-n4nHQM60bXQYySSnisV5QdXpZSA"` {
		t.Errorf("ETag = %s", got)
	}
	if got := ETag(nil); got != `W/"0-2jmj7l5rSw0yVb/vlWAYkK/YBwk"` {
		t.Errorf("ETag(empty) = %s", got)
	}
}

func TestSendConditional(t *testing.T) {
	body := []byte(`{"ok":true}`)
	tag := ETag(body)
	for _, c := range []struct {
		method string
		hdr    map[string]string
		status int
		body   string
	}{
		{"GET", nil, 200, string(body)},
		{"HEAD", nil, 200, ""},
		{"GET", map[string]string{"If-None-Match": tag}, 304, ""},
		{"GET", map[string]string{"If-None-Match": `"x", ` + tag}, 304, ""},
		{"GET", map[string]string{"If-None-Match": tag, "Cache-Control": "no-cache"}, 200, string(body)},
		// fresh 2 (G234): If-None-Match takes precedence over If-Modified-Since.
		{"GET", map[string]string{"If-None-Match": tag, "If-Modified-Since": "Mon, 01 Jan 2024 00:00:00 GMT"}, 304, ""},
		{"GET", map[string]string{"If-None-Match": "*", "If-Modified-Since": "x"}, 304, ""},
		{"GET", map[string]string{"If-Modified-Since": "Mon, 01 Jan 2024 00:00:00 GMT"}, 200, string(body)},
		{"PUT", map[string]string{"If-None-Match": tag}, 200, string(body)},
	} {
		r := httptest.NewRequest(c.method, "/x", nil)
		for k, v := range c.hdr {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		Send(w, r, 200, "application/json; charset=utf-8", body)
		if w.Code != c.status || w.Body.String() != c.body {
			t.Errorf("%s %v: %d %q, want %d %q", c.method, c.hdr, w.Code, w.Body.String(), c.status, c.body)
		}
		if w.Header().Get("X-Powered-By") != "Express" {
			t.Errorf("no X-Powered-By")
		}
	}
}

func TestNoContentHasNoBodyOrETag(t *testing.T) {
	w := httptest.NewRecorder()
	NoContent(w)
	if w.Code != 204 || w.Body.Len() != 0 || w.Header().Get("ETag") != "" {
		t.Fatalf("%d %q %q", w.Code, w.Body.String(), w.Header().Get("ETag"))
	}
}

func TestReadBodyReplays(t *testing.T) {
	r := httptest.NewRequest("PUT", "/x", strings.NewReader("0123456789"))
	body, over, err := ReadBody(r, 4)
	if err != nil || !over || len(body) != 5 {
		t.Fatalf("body=%q over=%v err=%v", body, over, err)
	}
	rest, _ := io.ReadAll(r.Body)
	if string(rest) != "0123456789" {
		t.Fatalf("replay = %q", rest)
	}
}

func TestJSONBody(t *testing.T) {
	mk := func(ct, enc, body string) (*http.Request, []byte) {
		r := httptest.NewRequest("PUT", "/x", bytes.NewReader([]byte(body)))
		if ct != "" {
			r.Header.Set("Content-Type", ct)
		}
		if enc != "" {
			r.Header.Set("Content-Encoding", enc)
		}
		return r, []byte(body)
	}
	for _, c := range []struct {
		ct, enc, body string
		ok            bool
	}{
		{"application/json", "", `{"a":1}`, true},
		{"application/json; charset=utf-8", "", ` {"a":1} `, true},
		{"application/json; charset=latin1", "", `{"a":1}`, false},
		{"text/plain", "", `{"a":1}`, false},
		{"application/json", "gzip", `{"a":1}`, false},
		{"application/json", "", `[1]`, false},
		{"application/json", "", `null`, false},
		{"application/json", "", ``, false},
		{"application/json", "", `{"a":`, false},
	} {
		r, b := mk(c.ct, c.enc, c.body)
		if _, ok := JSONBody(r, b, false); ok != c.ok {
			t.Errorf("%q %q %q: ok=%v", c.ct, c.enc, c.body, ok)
		}
	}
}
