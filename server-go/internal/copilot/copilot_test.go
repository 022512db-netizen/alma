package copilot

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/authbase"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

type mock struct {
	mu   sync.Mutex
	reqs []string // "METHOD path auth"
	h    map[string]http.HandlerFunc
}

func (m *mock) on(key string, h http.HandlerFunc) {
	m.mu.Lock()
	m.h[key] = h
	m.mu.Unlock()
}

func (m *mock) seen() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.reqs...)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func newSvc(t *testing.T) (*Service, *mock) {
	t.Helper()
	m := &mock{h: map[string]http.HandlerFunc{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		key := r.Method + " " + r.URL.EscapedPath()
		m.mu.Lock()
		m.reqs = append(m.reqs, key+" "+r.Header.Get("Authorization"))
		h := m.h[key]
		m.mu.Unlock()
		if h == nil {
			http.NotFound(w, r)
			return
		}
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	t.Setenv(authbase.Env, srv.URL)
	return &Service{DataDir: t.TempDir(), Client: srv.Client()}, m
}

func marshal(v any) string { return string(jsonx.Marshal(v)) }

func TestAccountStore(t *testing.T) {
	s, m := newSvc(t)
	ctx := context.Background()
	if ok, err := s.IsAuthenticated(ctx); ok || err != nil {
		t.Fatalf("empty: %v %v", ok, err)
	}
	if _, err := s.SaveAccount("tok-b", "bob", "https://x/b.png"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveAccount("tok-a", "alice", 5); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(s.dir(), "broken.json"), []byte("{"), 0o644)
	list, _ := s.ListAccounts()
	if got := marshal(list); got != `[{"id":"alice","username":"alice","avatar":5},{"id":"bob","username":"bob","avatar":"https://x/b.png"}]` {
		t.Fatalf("list %s", got)
	}
	s.RemoveAccount("alice")
	list, _ = s.ListAccounts()
	if len(list) != 1 {
		t.Fatalf("after remove %s", marshal(list))
	}

	// Without a username the account is GitHub's login.
	m.on("GET /api.github.com/user", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "token gho_x" {
			writeJSON(w, 401, map[string]any{})
			return
		}
		writeJSON(w, 200, map[string]any{"login": "carol", "avatar_url": "https://x/c.png"})
	})
	info, err := s.SaveCopilotToken(ctx, "gho_x", "")
	if err != nil || marshal(info) != `{"id":"carol","username":"carol","avatar":"https://x/c.png"}` {
		t.Fatalf("save via GitHub: %s %v", marshal(info), err)
	}
	if _, err := s.SaveCopilotToken(ctx, "gho_bad", ""); err == nil || err.Error() != "Failed to save token" {
		t.Fatalf("bad token: %v", err)
	}
}

func TestLegacyMigration(t *testing.T) {
	s, m := newSvc(t)
	m.on("GET /api.github.com/user", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"login": "legacy-user", "avatar_url": "a"})
	})
	os.WriteFile(s.legacy(), []byte("gho_legacy"), 0o600)
	if ok, _ := s.IsAuthenticated(context.Background()); !ok {
		t.Fatal("not migrated")
	}
	if b, _ := os.ReadFile(s.tokenPath("legacy-user")); string(b) != "gho_legacy" {
		t.Fatalf("token %q", b)
	}
	if _, err := os.Stat(s.legacy()); !os.IsNotExist(err) {
		t.Fatalf("legacy file kept: %v", err)
	}

	// GitHub unreachable: the account is "default". Migration runs once per
	// service.
	s2, _ := newSvc(t)
	os.WriteFile(s2.legacy(), []byte("gho_l2"), 0o600)
	s2.IsAuthenticated(context.Background())
	if b, _ := os.ReadFile(s2.tokenPath("default")); string(b) != "gho_l2" {
		t.Fatalf("default token %q", b)
	}
	os.WriteFile(s2.legacy(), []byte("gho_l3"), 0o600)
	s2.IsAuthenticated(context.Background())
	if _, err := os.Stat(s2.legacy()); err != nil {
		t.Fatal("migrated twice")
	}
}

func TestTokenCacheAnd401(t *testing.T) {
	s, m := newSvc(t)
	ctx := context.Background()
	now := time.Unix(1_800_000_000, 0)
	s.Now = func() time.Time { return now }
	if _, err := s.TokenForAccount(ctx, "nobody", nil); err == nil || err.Error() != `No access token found for account "nobody". Please authenticate first.` {
		t.Fatalf("no account: %v", err)
	}
	s.SaveAccount("gho_1", "u1", "")
	exp := now.Unix() + 301
	m.on("GET /api.github.com/copilot_internal/v2/token", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "token gho_revoked" {
			writeJSON(w, 401, map[string]any{})
			return
		}
		if r.Header.Get("Editor-Version") != "vscode/1.104.1" || r.Header.Get("X-Custom") != "c" {
			writeJSON(w, 400, map[string]any{})
			return
		}
		writeJSON(w, 200, map[string]any{"token": "cop", "expires_at": exp})
	})
	custom := []kv{{"x-custom", "c"}}
	if tok, err := s.TokenForAccount(ctx, "u1", custom); err != nil || authbase.Opt(tok, "token") != "cop" {
		t.Fatalf("token: %v %v", tok, err)
	}
	s.TokenForAccount(ctx, "u1", custom)
	if n := len(m.seen()); n != 1 {
		t.Fatalf("cached token refetched: %d", n)
	}
	now = now.Add(time.Second) // 300 s left: fetched again
	s.TokenForAccount(ctx, "u1", custom)
	if n := len(m.seen()); n != 2 {
		t.Fatalf("stale token not refetched: %d", n)
	}

	s.SaveAccount("gho_revoked", "u0", "")
	if _, err := s.TokenForAccount(ctx, "u0", nil); err == nil || err.Error() != "Access token expired. Please re-authenticate." {
		t.Fatalf("401: %v", err)
	}
	if _, err := os.Stat(s.tokenPath("u0")); !os.IsNotExist(err) {
		t.Fatal("401 kept the account")
	}
}

func TestFetchModels(t *testing.T) {
	s, m := newSvc(t)
	s.SaveAccount("gho_1", "u1", "")
	m.on("GET /api.github.com/copilot_internal/v2/token", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"token": "cop", "expires_at": time.Now().Unix() + 3600})
	})
	var mu sync.Mutex
	enabled := false
	m.on("POST /api.githubcopilot.com/models/g%2F1/policy", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		enabled = true
		mu.Unlock()
		writeJSON(w, 200, map[string]any{})
	})
	chat := func(id, name, version string, extra map[string]any) map[string]any {
		o := map[string]any{"id": id, "name": name, "version": version, "model_picker_enabled": true,
			"capabilities": map[string]any{"type": "chat", "tokenizer": "o200k", "limits": map[string]any{"max_prompt_tokens": 100, "max_output_tokens": 10}, "supports": map[string]any{"streaming": true, "tool_calls": true}}}
		for k, v := range extra {
			o[k] = v
		}
		return o
	}
	m.on("GET /api.githubcopilot.com/models", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		state := "disabled"
		if enabled {
			state = "enabled"
		}
		mu.Unlock()
		writeJSON(w, 200, map[string]any{"data": []any{
			chat("a-old", "A", "2025-01", nil),
			chat("a-new", "A", "2025-06", map[string]any{"supported_endpoints": []any{"/responses"}}),
			chat("g/1", "G", "1", map[string]any{"policy": map[string]any{"state": state}}),
			chat("still", "Still", "1", map[string]any{"policy": map[string]any{"state": "disabled"}}),
			chat("cat", "Cat", "1", map[string]any{"model_picker_enabled": false, "model_picker_category": "lightweight"}),
			chat("hidden", "Hidden", "1", map[string]any{"model_picker_enabled": false}),
			map[string]any{"id": "emb", "name": "Emb", "capabilities": map[string]any{"type": "embeddings"}},
		}})
	})
	models, err := s.FetchModels(context.Background(), "u1")
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"id":"a-new","name":"A","tokenizer":"o200k","maxInputTokens":100,"maxOutputTokens":10,"streaming":true,"tools":true,"useResponses":true},` +
		`{"id":"g/1","name":"G","tokenizer":"o200k","maxInputTokens":100,"maxOutputTokens":10,"streaming":true,"tools":true,"useResponses":false},` +
		`{"id":"cat","name":"Cat","tokenizer":"o200k","maxInputTokens":100,"maxOutputTokens":10,"streaming":true,"tools":true,"useResponses":false}]`
	if got := marshal(models); got != want {
		t.Fatalf("models\n got %s\nwant %s", got, want)
	}
	seen := strings.Join(m.seen(), "\n")
	if strings.Count(seen, "POST ") != 2 || strings.Count(seen, "GET /api.githubcopilot.com/models Bearer cop") != 2 {
		t.Fatalf("requests:\n%s", seen)
	}
	// getModels answers from the cache; clearModelsCache drops it.
	before := len(m.seen())
	s.Models(context.Background(), "")
	if len(m.seen()) != before {
		t.Fatal("getModels refetched")
	}
	s.ClearModelsCache()
	s.Models(context.Background(), "")
	if len(m.seen()) == before {
		t.Fatal("cleared cache not refetched")
	}
}

func TestServeNode(t *testing.T) {
	s, _ := newSvc(t)
	call := func(body string) string {
		w := httptest.NewRecorder()
		s.ServeNode(w, httptest.NewRequest("POST", NodeBridgePath, strings.NewReader(body)))
		return strings.TrimSpace(w.Body.String())
	}
	if got := call(`{"op":"saveAccount","accessToken":"t","login":"z","avatar":null}`); got != `{"value":{"id":"z","username":"z","avatar":null}}` {
		t.Fatalf("saveAccount %s", got)
	}
	if got := call(`{"op":"isAccountAuthenticated","accountId":"z"}`); got != `{"value":true}` {
		t.Fatalf("isAccountAuthenticated %s", got)
	}
	if got := call(`{"op":"getAccountMeta","accountId":"none"}`); got != `{"value":null}` {
		t.Fatalf("getAccountMeta %s", got)
	}
	if got := call(`{"op":"listAccounts"}`); got != `{"value":[{"id":"z","username":"z","avatar":null}]}` {
		t.Fatalf("listAccounts %s", got)
	}
	if got := call(`{"op":"getTokenForAccount","accountId":"none"}`); got != `{"error":"No access token found for account \"none\". Please authenticate first."}` {
		t.Fatalf("getTokenForAccount %s", got)
	}
	if got := call(`{"op":"logout"}`); got != `{}` {
		t.Fatalf("logout %s", got)
	}
	if got := call(`{"op":"isAuthenticated"}`); got != `{"value":false}` {
		t.Fatalf("isAuthenticated %s", got)
	}
	if got := call(`{"op":"x"}`); got != `{"error":"unknown op x"}` {
		t.Fatalf("unknown %s", got)
	}
}
