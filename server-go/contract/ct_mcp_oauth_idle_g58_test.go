//go:build contract

package contract

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// TestCtMCPOAuthIdleG58: a remote MCP server without an OAuth token
// connects (here: fails to, the endpoint is a 404) with its error listed,
// and on a fresh lazy go server the connect's OAuth prepare and token
// reads are answered from mcp_oauth_tokens without starting Node (with
// the kill switch ALMA_NODE_GEN_LAZY_MCPOAUTH=1 they are Node's again):
//
//	ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtMCPOAuthIdleG58$' sh scripts/contract.sh go
func TestCtMCPOAuthIdleG58(t *testing.T) {
	logf := os.Getenv("ALMA_CT_SERVER_LOG")
	fresh := os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_SERVER") == "go" && os.Getenv("ALMA_CT_LAZY_FRESH") == "1" && logf != "" &&
		os.Getenv("ALMA_NODE_GEN_LAZY_MCPOAUTH") != "1"
	if fresh {
		if b, _ := os.ReadFile(logf); strings.Contains(string(b), "[GoLazy] wake") {
			fresh = false
		}
	}
	c := newClient(t)
	hits := make(chan string, 64)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case hits <- r.Header.Get("Authorization"):
		default:
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	name := uniq("ct-g58-remote")
	t.Cleanup(func() { ctMCPRemove(t, c, name) })
	// route: POST /api/mcp-servers
	c.post("/api/mcp-servers", map[string]any{"name": name, "config": map[string]any{"url": srv.URL + "/mcp"}}).Want(201)
	// route: GET /api/mcp-servers
	eventually(t, 40*time.Second, "remote server reports its error", func() bool {
		s := ctMCPServerByID(c, name)
		return s != nil && s["status"] == "disconnected" && str(s["lastError"]) != ""
	})
	select {
	case a := <-hits:
		if a != "" {
			t.Fatalf("no token, yet the request carried Authorization %q", a)
		}
	default:
		t.Fatal("the remote server was never asked")
	}
	if fresh {
		b, _ := os.ReadFile(logf)
		if !strings.Contains(string(b), "[MCP OAuth:"+name+"] No token found, authorization required") {
			t.Fatal("no prepare logged for " + name)
		}
		g21NoNode(t, logf, "remote MCP connect")
	}
}
