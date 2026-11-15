package poppy

import (
	"context"
	"encoding/json"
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

// TestLiveOperatorSignature has the real identity service sign a request
// and verifies it with the key the real UCP profile publishes.
// ALMA_POPPY_LIVE_SIGN=1 go test -run TestLiveOperatorSignature
func TestLiveOperatorSignature(t *testing.T) {
	if os.Getenv("ALMA_POPPY_LIVE_SIGN") == "" {
		t.Skip("ALMA_POPPY_LIVE_SIGN not set")
	}
	s := &Service{DataDir: t.TempDir()}
	ctx := context.Background()
	body := []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	req, _ := http.NewRequestWithContext(ctx, "POST", "https://shop.example/api/ucp/mcp?a=1", strings.NewReader(string(body)))
	req.Host = req.URL.Host
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Poppy-Session", "x.y.z")
	profile := s.signerURL() + "/ucp/2026-08-25.json"
	req.Header.Set("UCP-Agent", ucpAgentHeader(profile))
	s.signOperator(ctx, req, body, profile)
	resp, err := http.Get(profile)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Keys []map[string]any `json:"keys"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil || len(doc.Keys) != 1 {
		t.Fatalf("profile keys: %v %v", doc.Keys, err)
	}
	resp.Body.Close()
	if sc := checkSignature(req, body, pubFromJWK(doc.Keys[0])); sc.err != "" {
		t.Fatalf("%s: %+v\n%s\n%s", sc.err, sc, req.Header.Get("Signature-Input"), req.Header.Get("Signature-Agent"))
	}
	t.Logf("verified: %s", req.Header.Get("Signature-Input"))
}
