package mcpclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// fakeSigner stands in for poppy.Service: it records what each remote
// server asked for and marks the requests of the clients it wraps.
type fakeSigner struct {
	mu    sync.Mutex
	calls map[string]string // server name -> domain
}

type markTransport struct{ base http.RoundTripper }

func (m markTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Poppy-Session", "signed")
	return m.base.RoundTrip(r)
}

func (f *fakeSigner) MCPClient(_ context.Context, name, _, domain string, c *http.Client) *http.Client {
	f.mu.Lock()
	f.calls[name] = domain
	f.mu.Unlock()
	if domain == "off" {
		return c
	}
	out := *c
	out.Transport = markTransport{base: http.DefaultTransport}
	return &out
}

func TestRemoteServersGetPoppySigner(t *testing.T) {
	var mu sync.Mutex
	signed := map[string]int{} // path -> signed requests
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.Header.Get("Poppy-Session") == "signed" {
			mu.Lock()
			signed[r.URL.Path]++
			mu.Unlock()
		}
		var msg struct {
			ID     any    `json:"id"`
			Method string `json:"method"`
		}
		json.NewDecoder(r.Body).Decode(&msg)
		if msg.ID == nil {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		var result any = map[string]any{}
		switch msg.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]any{"name": "t", "version": "1"}}
		case "tools/list":
			result = map[string]any{"tools": []any{}}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": result})
	}))
	defer srv.Close()

	cfg := `{"mcpServers":{
		"shop":{"url":"` + srv.URL + `/shop","poppy":" allbirds.com "},
		"plain":{"url":"` + srv.URL + `/plain","poppy":false},
		"auto":{"url":"` + srv.URL + `/auto"}}}`
	m, _, _ := newTestManager(t, cfg)
	f := &fakeSigner{calls: map[string]string{}}
	m.Poppy = f
	m.Initialize(context.Background())
	defer m.StopAll()

	got := jsonx.MarshalString(m.View().Status())
	for _, name := range []string{"shop", "plain", "auto"} {
		if !strings.Contains(got, `{"name":"`+name+`","initialized":true`) {
			t.Fatalf("%s didn't connect: %s", name, got)
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.calls["shop"] != "allbirds.com" || f.calls["plain"] != "off" || f.calls["auto"] != "" {
		t.Fatalf("signer calls %v", f.calls)
	}
	mu.Lock()
	defer mu.Unlock()
	if signed["/shop"] == 0 || signed["/auto"] == 0 || signed["/plain"] != 0 {
		t.Fatalf("signed requests %v", signed)
	}
}
