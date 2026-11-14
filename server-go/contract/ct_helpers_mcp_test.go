//go:build contract

// MCP helpers: a stdio MCP server (testdata/mcp-stdio-server.mjs, run with
// the node on this machine's PATH — the suite runs next to the server)
// registered through /api/mcp-servers.
package contract

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// ctMCPScript returns the absolute path of the stdio MCP test server and
// the node binary to run it with.
func ctMCPScript(t *testing.T) (node, script string) {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	script = filepath.Join(wd, "testdata", "mcp-stdio-server.mjs")
	if _, err := os.Stat(script); err != nil {
		t.Fatalf("mcp test server: %v", err)
	}
	node, err = exec.LookPath("node")
	if err != nil {
		t.Skip("node is not on PATH")
	}
	return node, script
}

// ctMCPStatus returns the /api/mcp-client/status entry for name, or nil.
func ctMCPStatus(c *ctClient, name string) map[string]any {
	for _, s := range c.get("/api/mcp-client/status").Want(200).Obj()["servers"].([]any) {
		if m, _ := s.(map[string]any); m != nil && m["name"] == name {
			return m
		}
	}
	return nil
}

// ctMCPServer registers the stdio test server under a unique name, waits
// until the client is connected to it, and removes it (waiting for the
// client to let go) when the test ends. It returns the name.
func ctMCPServer(t *testing.T, c *ctClient) string {
	t.Helper()
	node, script := ctMCPScript(t)
	name := uniq("ct-mcp")
	// route: POST /api/mcp-servers
	c.post("/api/mcp-servers", map[string]any{
		"name":   name,
		"config": map[string]any{"command": node, "args": []string{script, name}},
	}).Want(201)
	t.Cleanup(func() { ctMCPRemove(t, c, name) })
	ctMCPWaitConnected(t, c, name)
	return name
}

func ctMCPWaitConnected(t *testing.T, c *ctClient, name string) {
	t.Helper()
	eventually(t, 30*time.Second, "MCP server "+name+" connected", func() bool {
		s := ctMCPStatus(c, name)
		return s != nil && s["initialized"] == true
	})
}

// ctMCPRemove deletes the server config (if present) and waits until the
// live client no longer lists it.
func ctMCPRemove(t *testing.T, c *ctClient, name string) {
	r := c.del("/api/mcp-servers/" + esc(name))
	if r.Status != 204 && r.Status != 404 {
		t.Errorf("cleanup DELETE /api/mcp-servers/%s: %d", name, r.Status)
		return
	}
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if ctMCPStatus(c, name) == nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	// A refresh can race the DELETE's background refresh; force one.
	c.post("/api/mcp-client/refresh", nil)
}
