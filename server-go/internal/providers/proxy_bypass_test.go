package providers

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestIsPrivateOrLocalHost(t *testing.T) {
	priv := []string{
		"localhost", "api.localhost", "127.0.0.1", "127.0.1.1", "::1", "[::1]", "::ffff:127.0.0.1",
		"0.0.0.0", "::", "10.0.0.5", "172.16.3.4", "172.31.255.254", "192.168.1.233",
		"169.254.1.2", "fc00::1", "fd12:3456::1", "fe80::1%en0", "::ffff:192.168.1.10",
		"ollama.local", "magpie.internal",
	}
	for _, h := range priv {
		if !isPrivateOrLocalHost(h) {
			t.Errorf("isPrivateOrLocalHost(%q) = false, want true", h)
		}
	}
	pub := []string{
		"api.openai.com", "1.1.1.1", "8.8.8.8", "172.15.0.1", "172.32.0.1",
		"192.167.1.1", "11.0.0.1", "100.64.0.1", "2606:4700:4700::1111", "notinternal.example",
	}
	for _, h := range pub {
		if isPrivateOrLocalHost(h) {
			t.Errorf("isPrivateOrLocalHost(%q) = true, want false", h)
		}
	}
}

func TestShouldBypassProxyURL(t *testing.T) {
	t.Setenv("NO_PROXY", "llm.corp.example, .myorg.net, 100.64.0.0/10, 2001:db8::/32, specific.host:8443, <local>")
	t.Setenv("no_proxy", "")

	check := func(raw, custom string, want bool) {
		t.Helper()
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if got := shouldBypassProxyURL(u, custom); got != want {
			t.Errorf("shouldBypassProxyURL(%q, %q) = %v, want %v", raw, custom, got, want)
		}
	}

	// Private / LAN always bypassed
	check("http://192.168.1.233:5566/v1/chat/completions", "", true)
	check("http://10.0.0.5:8080/v1", "", true)
	check("http://ollama.local:11434/v1", "", true)

	// NO_PROXY rules
	check("https://llm.corp.example/v1", "", true)
	check("https://sub.llm.corp.example/v1", "", true)
	check("https://notllm.corp.example/v1", "", false)
	check("https://api.myorg.net/v1", "", true)
	check("https://notmyorg.net/v1", "", false)
	check("http://100.64.5.6:8000/v1", "", true)
	check("http://100.128.0.1:8000/v1", "", false)
	check("http://[2001:db8::42]:8080/v1", "", true)
	check("https://specific.host:8443/v1", "", true)
	check("https://specific.host:443/v1", "", false)
	check("http://intranet:8080/v1", "", true)

	// Custom network.proxy.bypass
	check("https://api.openai.com/v1", "", false)
	check("https://api.openai.com/v1", "*.openai.com", true)
	check("https://openai.com/v1", "*.openai.com", true)
	check("https://api.openai.com/v1", "*", true)
}

func TestBuildChildNoProxy(t *testing.T) {
	t.Setenv("NO_PROXY", "localhost,custom.lan")
	t.Setenv("no_proxy", "")
	got := buildChildNoProxy("*.corp.example")
	for _, want := range []string{"localhost", "127.0.0.1", "192.168.0.0/16", "10.0.0.0/8", ".internal", "custom.lan", "*.corp.example"} {
		if !strings.Contains(got, want) {
			t.Errorf("buildChildNoProxy missing %q: %q", want, got)
		}
	}
}

func TestLLMFetchBypassesProxyForNoProxyAndPrivate(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "ok")
	}))
	defer up.Close()
	proxyAddr, targets := connectProxy(t, strings.TrimPrefix(up.URL, "http://"))
	host, port, _ := strings.Cut(proxyAddr, ":")

	// Configure a manual proxy + custom bypass for *.byp.invalid
	db := llmDB(t, `{"proxy":{"enabled":true,"type":"http","host":"`+host+`","port":`+port+`,"bypass":"*.byp.invalid"},"llmTimeout":0}`)
	fetch := LLMFetch(LLMFetchOptions{DB: db})

	// Non-bypassed host routes through proxy
	req, _ := http.NewRequest(http.MethodPost, "http://proxied.invalid/v1/chat/completions", strings.NewReader("{}"))
	resp, err := fetch(req)
	if err != nil {
		t.Fatalf("proxied request failed: %v", err)
	}
	resp.Body.Close()
	if got := targets(); len(got) != 1 || got[0] != "proxied.invalid:80" {
		t.Fatalf("expected proxied target, got %v", got)
	}

	// Bypassed host (*.byp.invalid) skips the proxy and tries direct (which fails on .invalid without touching proxy)
	req, _ = http.NewRequest(http.MethodPost, "http://api.byp.invalid/v1/chat/completions", strings.NewReader("{}"))
	if _, err := fetch(req); err == nil {
		t.Fatal("bypassed .invalid host unexpectedly succeeded via proxy")
	}
	if got := targets(); len(got) != 1 {
		t.Fatalf("bypassed host went through proxy: %v", got)
	}

	// System proxy resolver is NOT asked for private LAN or bypassed hosts
	sysDB := llmDB(t, `{"proxy":{"enabled":true,"type":"system","bypass":"*.byp.invalid"},"llmTimeout":0}`)
	asked := 0
	sysFetch := LLMFetch(LLMFetchOptions{DB: sysDB, ResolveSystemProxy: func(ctx context.Context, origin string) (string, error) {
		asked++
		return "http://" + proxyAddr, nil
	}})
	req, _ = http.NewRequest(http.MethodGet, "http://api.byp.invalid/v1", nil)
	_, _ = sysFetch(req)
	if asked != 0 {
		t.Fatalf("system proxy resolver was called %d times for bypassed host", asked)
	}
}
