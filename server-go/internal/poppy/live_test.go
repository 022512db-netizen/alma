package poppy

import (
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

// TestLive discovers a real Company and signs a real request with the real
// signer. ALMA_POPPY_LIVE=www.allbirds.com go test -run TestLive
func TestLive(t *testing.T) {
	domain := os.Getenv("ALMA_POPPY_LIVE")
	if domain == "" {
		t.Skip("ALMA_POPPY_LIVE not set")
	}
	s := &Service{DataDir: t.TempDir()}
	ctx := context.Background()
	c, err := s.Discover(ctx, domain, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("domain=%s version=%s/%s identifier=%s signIn=%v ext=%s", c.Domain, c.DocVersion, c.Version, c.Identifier, c.SignIn, c.Extensions)
	r, err := s.Do(ctx, Request{Domain: domain, URL: "https://" + c.Domain + "/", ThreadID: "live"})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("page: %d %s (%s) %d bytes", r.Status, r.URL, r.Kind, len(r.Body))
	if err := s.loadUCP(ctx, c); err != nil {
		t.Fatal(err)
	}
	t.Logf("ucp endpoints: %v", c.ucp)
	// An MCP connection to the first UCP endpoint: initialize, signed.
	if len(c.ucp) > 0 {
		base := &http.Client{}
		mc := s.MCPClient(ctx, "live", c.ucp[0], domain, base)
		if mc == base {
			t.Fatalf("%s should be a Session destination", c.ucp[0])
		}
		body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"alma","version":"0"}}}`
		req, _ := http.NewRequestWithContext(ctx, "POST", c.ucp[0], strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		resp, err := mc.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 600))
		resp.Body.Close()
		t.Logf("mcp initialize: %d %s", resp.StatusCode, b)
	}
}
