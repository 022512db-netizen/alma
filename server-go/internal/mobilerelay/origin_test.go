package mobilerelay

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestRequestHeadersDropOrigin: a page opened through the relay has the
// relay's origin, which the local API refuses (originguard).
func TestRequestHeadersDropOrigin(t *testing.T) {
	o := jsonx.NewObject()
	o.Set("origin", "https://relay.example")
	o.Set("Sec-Fetch-Site", "same-origin")
	o.Set("x-keep", "1")
	h := requestHeaders(o)
	if h.Get("Origin") != "" || h.Get("Sec-Fetch-Site") != "" || h.Get("X-Keep") != "1" {
		t.Fatal(h)
	}
}
