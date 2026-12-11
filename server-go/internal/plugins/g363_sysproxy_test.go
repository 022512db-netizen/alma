package plugins

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestG363SystemProxyChecks: under network.proxy type "system" the update
// round fetches the registry through the proxy Go resolves, and hands Node
// the updates instead of waking it with check-updates; without a resolver
// it still defers, and the wake says why.
func TestG363SystemProxyChecks(t *testing.T) {
	e := newEnv(t, "a")
	if _, err := e.db.Exec(`CREATE TABLE IF NOT EXISTS app_settings (id TEXT PRIMARY KEY, settings_data TEXT NOT NULL, created_at TEXT, updated_at TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec(`INSERT OR REPLACE INTO app_settings (id, settings_data) VALUES ('default', ?)`, `{"network":{"proxy":{"enabled":true,"type":"system"}}}`); err != nil {
		t.Fatal(err)
	}
	// The fake proxy: a CONNECT tunnel to the registry host (as undici's
	// ProxyAgent asks), the registry answered inside it.
	proxied := 0
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect || r.Host != "registry.g363.invalid:80" {
			http.Error(w, "unexpected "+r.Method+" "+r.Host, http.StatusBadGateway)
			return
		}
		conn, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		rw.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n")
		rw.Flush()
		req, err := http.ReadRequest(rw.Reader)
		if err != nil || req.URL.Path != "/registry.json" {
			return
		}
		proxied++
		body := `{"plugins":[{"id":"a","version":"3.0.0","repository":"https://github.com/o/p","path":"a"}]}`
		rw.WriteString("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nConnection: close\r\nContent-Length: " + strconv.Itoa(len(body)) + "\r\n\r\n" + body)
		rw.Flush()
	}))
	t.Cleanup(proxy.Close)
	old := RegistryURL
	RegistryURL = "http://registry.g363.invalid/registry.json"
	t.Cleanup(func() { RegistryURL = old })

	whys := map[string]string{}
	host := e.svc.Host
	e.svc.Host = func(ctx context.Context, op string, args *jsonx.Object) (*jsonx.Object, error) {
		whys[op] = httpx.DeferWhyOf(ctx)
		return host(ctx, op, args)
	}

	// No resolver: the fetch is Node's, and the wake names it.
	e.svc.checkRound(context.Background())
	if w, ok := whys["check-updates"]; !ok || w != "registry fetch" {
		t.Fatalf("no resolver: check-updates why %q (%v), ops %v", w, ok, e.host.ops)
	}
	if proxied != 0 {
		t.Fatalf("proxied %d without a resolver", proxied)
	}

	// Go resolves the system proxy: the round is Go's.
	var targets []string
	e.svc.ResolveSystemProxy = func(_ context.Context, target string) (string, error) {
		targets = append(targets, target)
		return proxy.URL, nil
	}
	whys = map[string]string{}
	e.svc.checkRound(context.Background())
	if _, ok := whys["check-updates"]; ok {
		t.Fatalf("resolver: check-updates asked, ops %v", e.host.ops)
	}
	if e.host.ops[len(e.host.ops)-1] != "set-updates" || len(e.host.known) != 1 {
		t.Fatalf("resolver: ops %v known %v", e.host.ops, e.host.known)
	}
	want := jsonx.MarshalString([]any{update("a", "1.0.0", "3.0.0", "https://github.com/o/p/tree/main/a")})
	if got := jsonx.MarshalString(e.host.known); got != want {
		t.Fatalf("known %s, want %s", got, want)
	}
	if proxied != 1 || len(targets) != 1 || targets[0] != "http://registry.g363.invalid" {
		t.Fatalf("proxied %d targets %v", proxied, targets)
	}
}
