package mcpclient

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// A stdio server gets Settings → Network's proxy, its own env winning
// (Discord: xinmm).
func TestStdioEnvProxy(t *testing.T) {
	get := func(env []string, k string) string { return envLookup(env, k) }
	if got := get(stdioEnv(nil, ""), "HTTPS_PROXY"); got != "" {
		t.Fatalf("a proxy without one set: %q", got)
	}
	env := stdioEnv(nil, "http://127.0.0.1:7890")
	for _, k := range []string{"HTTP_PROXY", "HTTPS_PROXY"} {
		if got := get(env, k); got != "http://127.0.0.1:7890" {
			t.Errorf("%s = %q", k, got)
		}
	}
	if get(env, "NO_PROXY") == "" {
		t.Error("no NO_PROXY for local addresses")
	}
	own := jsonx.NewObject()
	own.Set("HTTPS_PROXY", "http://mine:1")
	if got := get(stdioEnv(own, "http://127.0.0.1:7890"), "HTTPS_PROXY"); got != "http://mine:1" {
		t.Errorf("the server's own env lost: %q", got)
	}
	if got := get(stdioEnv(nil, "socks5://h:1080"), "ALL_PROXY"); got != "socks5://h:1080" {
		t.Errorf("ALL_PROXY = %q", got)
	}
}
