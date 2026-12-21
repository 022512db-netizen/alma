package providers

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A LAN host Alma bypasses its proxy for is still reached through the
// proxy when direct does not connect: a company network whose own
// .internal / 10.x servers sit behind the local Clash (Discord: TheSiren).
// A host the user's own bypass list names stays direct only.
func TestLANBypassFallsBackToProxy(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "via "+r.Host)
	}))
	defer up.Close()
	proxyAddr, targets := connectProxy(t, strings.TrimPrefix(up.URL, "http://"))
	host, port, _ := strings.Cut(proxyAddr, ":")
	const target = "http://llm.thesiren.internal/v1/models"

	db := llmDB(t, `{"proxy":{"enabled":true,"type":"http","host":"`+host+`","port":`+port+`},"llmTimeout":0}`)
	f := &netFetcher{DB: db, Plain: true}
	for i := 0; i < 2; i++ { // the second rides the same tunnel
		res, err := f.Fetch(context.Background(), target, nil)
		if err != nil {
			t.Fatalf("fetch %d: %v", i, err)
		}
		if got := res.Text(); got != "via llm.thesiren.internal" {
			t.Fatalf("fetch %d: %q", i, got)
		}
	}
	fetch := LLMFetch(LLMFetchOptions{DB: db})
	req, _ := http.NewRequest(http.MethodPost, "http://llm2.thesiren.internal/v1/chat/completions", strings.NewReader("{}"))
	resp, err := fetch(req)
	if err != nil {
		t.Fatalf("LLM fetch: %v", err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(b) != "via llm2.thesiren.internal" {
		t.Fatalf("LLM fetch: %q", b)
	}
	if got := targets(); len(got) != 2 || got[0] != "llm.thesiren.internal:80" || got[1] != "llm2.thesiren.internal:80" {
		t.Fatalf("CONNECT targets %v", got)
	}

	db = llmDB(t, `{"proxy":{"enabled":true,"type":"http","host":"`+host+`","port":`+port+`,"bypass":"*.nope.internal"},"llmTimeout":0}`)
	if _, err := (&netFetcher{DB: db, Plain: true}).Fetch(context.Background(), "http://llm.nope.internal/v1/models", nil); err == nil {
		t.Fatal("a host the user bypasses went through the proxy")
	}
	if got := targets(); len(got) != 2 {
		t.Fatalf("CONNECT targets %v", got)
	}
}

// A proxy on this computer (Clash, Surge) routes LAN addresses itself, so
// a LAN host goes through it first and direct only when it fails; a proxy
// elsewhere keeps direct first (Discord: TheSiren).
func TestLANProxyFirstForLocalProxy(t *testing.T) {
	for host, want := range map[string]bool{"127.0.0.1": true, "localhost": true, "::1": true, "[::1]": true, "10.0.0.2": false, "proxy.corp": false} {
		if got := lanProxyFirst(proxySettings{Host: host}); got != want {
			t.Errorf("lanProxyFirst(%q) = %v", host, got)
		}
	}
	var tried []string
	dial := func(name string, fail bool) func(ctx context.Context, network, addr string) (net.Conn, error) {
		return func(ctx context.Context, network, addr string) (net.Conn, error) {
			tried = append(tried, name)
			if fail {
				return nil, errors.New(name + " failed")
			}
			a, b := net.Pipe()
			b.Close()
			return a, nil
		}
	}
	c, err := lanFallbackDial(dial("direct", false), dial("proxy", false), "127.0.0.1:7890", true)(context.Background(), "tcp", "10.1.2.3:443")
	if err != nil || strings.Join(tried, ",") != "proxy" {
		t.Fatalf("both up: %v %v", tried, err)
	}
	c.Close()

	tried = nil
	d := lanFallbackDial(dial("direct", false), dial("proxy", true), "127.0.0.1:7890", true)
	if c, err = d(context.Background(), "tcp", "10.1.2.4:443"); err != nil || strings.Join(tried, ",") != "proxy,direct" {
		t.Fatalf("proxy down: %v %v", tried, err)
	}
	c.Close()
	tried = nil
	if c, err = d(context.Background(), "tcp", "10.1.2.4:443"); err != nil || strings.Join(tried, ",") != "direct" {
		t.Fatalf("remembered direct: %v %v", tried, err)
	}
	c.Close()

	tried = nil
	if _, err = lanFallbackDial(dial("direct", true), dial("proxy", true), "127.0.0.1:7890", true)(context.Background(), "tcp", "10.1.2.5:443"); err == nil || err.Error() != "direct failed" {
		t.Fatalf("both down: %v", err)
	}

	tried = nil
	if c, err = lanFallbackDial(dial("direct", false), dial("proxy", false), "proxy.corp:3128", false)(context.Background(), "tcp", "10.1.2.6:443"); err != nil || strings.Join(tried, ",") != "direct" {
		t.Fatalf("remote proxy: %v %v", tried, err)
	}
	c.Close()
}
