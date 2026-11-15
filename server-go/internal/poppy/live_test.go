package poppy

import (
	"context"
	"os"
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
}
