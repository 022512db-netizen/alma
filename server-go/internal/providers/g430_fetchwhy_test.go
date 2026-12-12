package providers

import (
	"net/http"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
)

// G430: a models/fetch hand-off to Node says why.
func TestG430FetchWhy(t *testing.T) {
	r := newRig(t)
	r.up.handle = func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/bad/models":
			w.Write([]byte(`not json`))
		default:
			w.Write([]byte(`{"data":[{"id":"m1"},null]}`))
		}
	}
	r.insert(t, map[string]any{"id": "an", "type": "anthropic", "baseURL": r.url + "/v1", "apiKey": "sk-an"})
	r.insert(t, map[string]any{"id": "cp", "type": "copilot", "apiKey": "x"})
	r.insert(t, map[string]any{"id": "mo", "type": "moonshot", "baseURL": r.url + "/bad", "apiKey": "sk-mo"})
	r.insert(t, map[string]any{"id": "cu", "type": "custom", "baseURL": r.url + "/v1", "apiKey": "sk-cu", "customHeaders": `{"X":1}`})
	for id, want := range map[string]string{
		"an": "custom fetch error",
		"cp": "provider type copilot",
		"mo": "response not JSON",
		"cu": "custom header value not a string",
	} {
		_, err := r.do(t, "POST", "/api/providers/"+id+"/models/fetch", "")
		if got := httpx.DeferWhy(err); got != want {
			t.Errorf("%s: why %q (%v), want %q", id, got, err, want)
		}
	}
	if got := fetchErrWhy(unportedBecause("header name")); got != "fetch: header name" {
		t.Errorf("unported: %q", got)
	}
	if got := fetchErrWhy(errSystemProxy); got != "fetch: system proxy" {
		t.Errorf("system proxy: %q", got)
	}
}
