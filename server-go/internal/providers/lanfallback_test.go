package providers

import (
	"context"
	"io"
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
