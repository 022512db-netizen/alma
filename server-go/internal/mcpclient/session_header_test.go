package mcpclient

import (
	"context"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// An MCP call made for a chat names it as its model calls do, and says it is
// Alma (Discord: xinmm); a header the server's config sets wins.
func TestCommonHeadersSession(t *testing.T) {
	r := &remote{}
	h, err := r.commonHeaders(context.Background(), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if h.Get("User-Agent") != "alma" || h.Get("x-session-id") != "" || h.Get("X-Magpie-Session") != "" {
		t.Fatalf("no session: %v", h)
	}
	h, _ = r.commonHeaders(WithSession(context.Background(), "th-1"), "", "")
	if h.Get("x-session-id") != "th-1" || h.Get("X-Magpie-Session") != "th-1" {
		t.Fatalf("session: %v", h)
	}
	cfg := jsonx.NewObject()
	cfg.Set("User-Agent", "mine")
	cfg.Set("X-Magpie-Session", "fixed")
	r.headers = cfg
	h, _ = r.commonHeaders(WithSession(context.Background(), "th-1"), "", "")
	if h.Get("User-Agent") != "mine" || h.Get("X-Magpie-Session") != "fixed" || h.Get("x-session-id") != "th-1" {
		t.Fatalf("config wins: %v", h)
	}
}
