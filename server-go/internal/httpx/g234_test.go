package httpx

import (
	"net/http/httptest"
	"testing"
)

// TestG234FileFresh pins FileFresh to send 1.2.0 / fresh 2.0.0 (values
// checked against Node's fresh()).
func TestG234FileFresh(t *testing.T) {
	const etag, lm = `W/"8-19b7ca98c8e"`, "Fri, 02 Jan 2026 03:04:05 GMT"
	for i, c := range []struct {
		hdr       [][2]string
		fresh, ok bool
	}{
		{nil, false, true},
		{[][2]string{{"If-None-Match", etag}}, true, true},
		{[][2]string{{"If-None-Match", ` "x" ,  ` + etag + `  `}}, true, true},
		{[][2]string{{"If-None-Match", `"8-19b7ca98c8e"`}}, true, true},
		{[][2]string{{"If-None-Match", `"x"`}, {"If-None-Match", etag}}, true, true},
		{[][2]string{{"If-None-Match", `"x"`}}, false, true},
		{[][2]string{{"If-None-Match", "*"}}, true, true},
		{[][2]string{{"If-None-Match", etag}, {"If-Modified-Since", "x"}}, true, true},
		{[][2]string{{"If-None-Match", `"x"`}, {"If-Modified-Since", lm}}, false, true},
		{[][2]string{{"If-None-Match", etag}, {"Cache-Control", "max-age=0, no-cache"}}, false, true},
		{[][2]string{{"If-Modified-Since", lm}}, true, true},
		{[][2]string{{"If-Modified-Since", "Sat, 03 Jan 2026 00:00:00 GMT"}}, true, true},
		{[][2]string{{"If-Modified-Since", "Fri, 02 Jan 2026 03:04:04 GMT"}}, false, true},
		{[][2]string{{"If-Modified-Since", "x"}}, false, false},
		{[][2]string{{"If-Match", etag}}, false, false},
		{[][2]string{{"If-Unmodified-Since", lm}}, false, false},
		{[][2]string{{"Range", "bytes=0-1"}}, false, false},
		{[][2]string{{"Range", "bytes=0-1"}, {"If-None-Match", etag}}, true, true},
		{[][2]string{{"Range", "bytes=0-1"}, {"If-None-Match", `"x"`}}, false, false},
		{[][2]string{{"If-Range", etag}}, false, true},
	} {
		r := httptest.NewRequest("GET", "/x", nil)
		for _, h := range c.hdr {
			r.Header.Add(h[0], h[1])
		}
		if fresh, ok := FileFresh(r, etag, lm); fresh != c.fresh || ok != c.ok {
			t.Errorf("%d %v: fresh %v ok %v, want %v %v", i, c.hdr, fresh, ok, c.fresh, c.ok)
		}
	}

	w := httptest.NewRecorder()
	h := w.Header()
	for _, k := range []string{"Content-Type", "Content-Length", "Content-Encoding", "Content-Language", "Content-Range"} {
		h.Set(k, "v")
	}
	h.Set("ETag", etag)
	NotModified(w)
	if w.Code != 304 || w.Body.Len() != 0 || h.Get("ETag") != etag || h.Get("Content-Type") != "" || h.Get("Content-Length") != "" || h.Get("Content-Range") != "" {
		t.Fatalf("304: %d %v", w.Code, h)
	}

	t.Setenv("ALMA_NODE_FILE_CONDITIONAL", "")
	if ConditionalInNode() {
		t.Fatal("kill switch on")
	}
	t.Setenv("ALMA_NODE_FILE_CONDITIONAL", "1")
	if !ConditionalInNode() {
		t.Fatal("kill switch off")
	}
}
