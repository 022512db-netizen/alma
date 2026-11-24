//go:build contract

package contract

import (
	"os"
	"path/filepath"
	"testing"
)

// G22: GET /api/bun/status is resolveBunPath: the contract run's fake bun
// (ALMA_TEST_BUN_PATH) when it exists. A lazy Go server answers
// while Node is idle; the answer must be Node's once GET /api/plugins woke
// it.
func TestCtG22BunStatusIdle(t *testing.T) {
	c := newClient(t)
	fake := os.Getenv("ALMA_TEST_BUN_PATH")
	if fake == "" {
		t.Skip("ALMA_TEST_BUN_PATH is not set")
	}
	// A fake bun there (TestCtBunB33 writes its own, and removes it).
	if _, err := os.Stat(fake); err == nil {
		t.Skip("a fake bun is already there")
	}
	if err := os.MkdirAll(filepath.Dir(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(fake) })
	first := c.get("/api/bun/status").Want(200)
	if st := first.Obj(); st["installed"] != true || st["path"] != fake {
		t.Fatalf("status %s with the fake bun at %s", first.Body, fake)
	}
	c.get("/api/plugins").Want(200)
	second := c.get("/api/bun/status").Want(200)
	if string(first.Body) != string(second.Body) {
		t.Fatalf("idle answer %s, Node's %s", first.Body, second.Body)
	}
}
