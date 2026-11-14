package claudesub

import (
	"bytes"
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

// mock is the Anthropic side, reached through authbase's rewrite.
type mock struct {
	mu   sync.Mutex
	reqs []*http.Request
	body []string
	h    map[string]http.HandlerFunc
}

func (m *mock) on(path string, h http.HandlerFunc) {
	m.mu.Lock()
	m.h[path] = h
	m.mu.Unlock()
}

func (m *mock) count(path string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, r := range m.reqs {
		if r.URL.Path == path {
			n++
		}
	}
	return n
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) Add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

const (
	tokenPath  = "/platform.claude.com/v1/oauth/token"
	usagePath  = "/api.anthropic.com/api/oauth/usage"
	modelsPath = "/api.anthropic.com/v1/models"
)

func newSvc(t *testing.T) (*Service, *mock, *clock) {
	t.Helper()
	m := &mock{h: map[string]http.HandlerFunc{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		m.mu.Lock()
		m.reqs = append(m.reqs, r)
		m.body = append(m.body, string(b))
		h := m.h[r.URL.Path]
		m.mu.Unlock()
		if h == nil {
			http.NotFound(w, r)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(b))
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	t.Setenv(authbase.Env, srv.URL)
	c := &clock{t: time.UnixMilli(1_800_000_000_000)}
	s := &Service{DataDir: t.TempDir(), Home: t.TempDir(), Now: c.Now, FindCLI: func() string { return "" }}
	return s, m, c
}

func (s *Service) mustSave(t *testing.T, v map[string]any) {
	t.Helper()
	b, _ := json.Marshal(v)
	p, _ := jsonx.Parse(b)
	if err := s.save(p); err != nil {
		t.Fatal(err)
	}
}

func TestAccessTokenRefreshThreshold(t *testing.T) {
	s, m, c := newSvc(t)
	ctx := context.Background()
	if _, err := s.AccessToken(ctx); err == nil || err.Error() != "Not authenticated. Please login first." {
		t.Fatalf("signed out: %v", err)
	}
	m.on(tokenPath, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"access_token": "a2", "refresh_token": "r2", "expires_in": 3600, "account": map[string]any{"uuid": "u2"}})
	})
	now := float64(c.Now().UnixMilli())
	s.mustSave(t, map[string]any{"access_token": "a1", "refresh_token": "r1", "expires_at": now + 301000, "account_uuid": "u1"})
	if tok, err := s.AccessToken(ctx); err != nil || tok != "a1" {
		t.Fatalf("fresh: %v %v", tok, err)
	}
	if !s.IsTokenValid() || s.AccountUUID() != "u1" {
		t.Fatalf("valid/uuid: %v %v", s.IsTokenValid(), s.AccountUUID())
	}
	// 300 s left: the cache no longer answers and the stored token is refreshed.
	c.Add(time.Second)
	tok, err := s.AccessToken(ctx)
	if err != nil || tok != "a2" || m.count(tokenPath) != 1 {
		t.Fatalf("refreshed: %v %v (%d calls)", tok, err, m.count(tokenPath))
	}
	if m.body[0] != `{"grant_type":"refresh_token","refresh_token":"r1","client_id":"`+clientID+`"}` {
		t.Fatalf("refresh body %s", m.body[0])
	}
	if ua := m.reqs[0].Header.Get("User-Agent"); ua != "claude-cli/"+cliVersionFloor+" (external, cli)" {
		t.Fatalf("UA %q", ua)
	}
	raw, _ := os.ReadFile(s.tokenPath())
	want := `{"access_token":"a2","refresh_token":"r2","expires_in":3600,"expires_at":1800003601000,"account_uuid":"u2"}`
	if string(raw) != want {
		t.Fatalf("file %s", raw)
	}
}

func TestRefreshKeepsUUIDAndFailureLogsOut(t *testing.T) {
	s, m, _ := newSvc(t)
	ctx := context.Background()
	if _, err := s.RefreshTokens(ctx); err == nil || err.Error() != "No refresh token available. Please re-authenticate." {
		t.Fatalf("no token: %v", err)
	}
	m.on(tokenPath, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"access_token": "a2", "refresh_token": "r2", "expires_in": 60, "token_type": "Bearer"})
	})
	s.mustSave(t, map[string]any{"access_token": "a1", "refresh_token": "r1", "expires_at": 1, "account_uuid": "keep"})
	nt, err := s.RefreshTokens(ctx)
	if err != nil || authbase.Opt(nt, "account_uuid") != "keep" || authbase.Opt(nt, "token_type") != "Bearer" {
		t.Fatalf("refresh: %v %v", nt, err)
	}
	m.on(tokenPath, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 400, map[string]any{"error": "invalid_grant"})
	})
	if _, err := s.RefreshTokens(ctx); err == nil || err.Error() != "Failed to refresh tokens: 400" {
		t.Fatalf("refused: %v", err)
	}
	if s.IsAuthenticated() || s.cachedTokens() != nil {
		t.Fatal("still signed in after a refused refresh")
	}
}

func TestQuotaRetryAfter(t *testing.T) {
	s, m, _ := newSvc(t)
	var slept []time.Duration
	s.Sleep = func(_ context.Context, d time.Duration) { slept = append(slept, d) }
	s.mustSave(t, map[string]any{"access_token": "a", "refresh_token": "r", "expires_at": 1e15})
	var mu sync.Mutex
	limited := true
	m.on(usagePath, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		l := limited
		mu.Unlock()
		if l {
			w.Header().Set("Retry-After", "5")
			writeJSON(w, 429, map[string]any{})
			return
		}
		writeJSON(w, 200, map[string]any{"five_hour": map[string]any{"utilization": 2.5}, "seven_day": nil, "extra_usage": map[string]any{"is_enabled": true, "currency": "USD"}})
	})
	// The fetch layer retries the 429 itself; the service then waits
	// Retry-After+1 seconds (stubbed) and asks once more.
	s.Sleep = func(_ context.Context, d time.Duration) {
		slept = append(slept, d)
		mu.Lock()
		limited = false
		mu.Unlock()
	}
	q := s.Quota(context.Background())
	if string(jsonx.Marshal(q)) != `{"fiveHour":{"utilization":3},"subscriptionType":null,"extraUsage":{"isEnabled":true,"currency":"USD"}}` {
		t.Fatalf("quota %s", jsonx.Marshal(q))
	}
	if len(slept) != 1 || slept[0] != 6*time.Second {
		t.Fatalf("slept %v", slept)
	}
	if got := m.reqs[len(m.reqs)-1].Header.Get("Authorization"); got != "Bearer a" {
		t.Fatalf("auth %q", got)
	}
}

func TestCLICredentialsWin(t *testing.T) {
	s, m, c := newSvc(t)
	m.on(usagePath, func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, map[string]any{}) })
	dir := filepath.Join(s.Home, ".config", "claude")
	os.MkdirAll(dir, 0o755)
	exp, _ := json.Marshal(c.Now().UnixMilli() + 61000)
	os.WriteFile(filepath.Join(dir, ".credentials.json"), []byte(`{"claudeAiOauth":{"accessToken":"cli","expiresAt":`+string(exp)+`,"subscriptionType":"pro"}}`), 0o600)
	q := s.Quota(context.Background())
	if q.Val("subscriptionType") != "pro" || m.reqs[0].Header.Get("Authorization") != "Bearer cli" {
		t.Fatalf("quota %s / %q", jsonx.Marshal(q), m.reqs[0].Header.Get("Authorization"))
	}
	// Expiring within a minute: ignored, and Alma's own (absent) token is used.
	c.Add(time.Second)
	if q := s.Quota(context.Background()); q.Len() != 0 {
		t.Fatalf("quota without tokens %s", jsonx.Marshal(q))
	}
}

func TestModelsPaginationAndFallback(t *testing.T) {
	s, m, c := newSvc(t)
	s.mustSave(t, map[string]any{"access_token": "a", "refresh_token": "r", "expires_at": 1e15})
	m.on(modelsPath, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("after_id") == "" {
			writeJSON(w, 200, map[string]any{"data": []any{map[string]any{"id": "m1", "display_name": "M1", "max_input_tokens": 10}, map[string]any{"display_name": "no id"}}, "has_more": true, "last_id": "a b/c"})
			return
		}
		writeJSON(w, 200, map[string]any{"data": []any{map[string]any{"id": "m2", "max_tokens": 5}}, "has_more": false})
	})
	got := s.Models(context.Background(), false)
	if string(jsonx.Marshal(got)) != `[{"id":"m1","name":"M1","maxInputTokens":10},{"id":"m2","name":"m2","maxOutputTokens":5}]` {
		t.Fatalf("models %s", jsonx.Marshal(got))
	}
	if q := m.reqs[1].URL.RawQuery; q != "limit=1000&after_id=a+b%2Fc" {
		t.Fatalf("page 2 query %q", q)
	}
	if v := m.reqs[0].Header.Get("anthropic-version"); v != "2023-06-01" {
		t.Fatalf("anthropic-version %q", v)
	}
	// Cached for five minutes; a failed forced refresh keeps the stale list.
	s.Models(context.Background(), false)
	if m.count(modelsPath) != 2 {
		t.Fatalf("not cached: %d calls", m.count(modelsPath))
	}
	m.on(modelsPath, func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 404, map[string]any{}) })
	if got := s.Models(context.Background(), true); len(got) != 2 {
		t.Fatalf("stale fallback %s", jsonx.Marshal(got))
	}
	c.Add(time.Hour)
	fresh := &Service{DataDir: s.DataDir, Home: s.Home, Now: c.Now, FindCLI: s.FindCLI}
	if got := fresh.Models(context.Background(), false); len(got) != len(staticModels()) {
		t.Fatalf("static fallback %s", jsonx.Marshal(got))
	}
}

func TestServeNode(t *testing.T) {
	s, _, _ := newSvc(t)
	call := func(body string) string {
		w := httptest.NewRecorder()
		s.ServeNode(w, httptest.NewRequest("POST", NodeBridgePath, strings.NewReader(body)))
		return strings.TrimSpace(w.Body.String())
	}
	if got := call(`{"op":"isAuthenticated"}`); got != `{"value":false}` {
		t.Fatalf("isAuthenticated %s", got)
	}
	if got := call(`{"op":"getAccessToken"}`); got != `{"error":"Not authenticated. Please login first."}` {
		t.Fatalf("getAccessToken %s", got)
	}
	if got := call(`{"op":"saveTokens","tokens":{"access_token":"x","refresh_token":"y","expires_at":1e15,"account_uuid":"u"}}`); got != `{}` {
		t.Fatalf("saveTokens %s", got)
	}
	if got := call(`{"op":"getAccountUuid"}`); got != `{"value":"u"}` {
		t.Fatalf("getAccountUuid %s", got)
	}
	if got := call(`{"op":"getAccessToken"}`); got != `{"value":"x"}` {
		t.Fatalf("getAccessToken %s", got)
	}
	if got := call(`{"op":"logout"}`); got != `{}` || s.IsAuthenticated() {
		t.Fatalf("logout %s", got)
	}
	if got := call(`{"op":"nope"}`); got != `{"error":"unknown op nope"}` {
		t.Fatalf("unknown %s", got)
	}
}
