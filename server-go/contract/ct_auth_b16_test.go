//go:build contract

package contract

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// B16: the Claude subscription and Copilot account services against an
// in-process mock of Anthropic's and GitHub's endpoints. contract.sh
// starts the server with ALMA_TEST_AUTH_BASE=http://127.0.0.1:<auth port>,
// so https://<host><path> reaches this mock as /<host><path>; no test
// talks to a real service. The flow's transcript (route answers, the
// requests the mock saw, the token files) is compared with
// testdata/auth-b16.golden.txt, recorded from Node.

type ctAuthReq struct {
	Method, Path, Query, Body string
	Header                    http.Header
}

type ctAuthMock struct {
	mu       sync.Mutex
	reqs     []ctAuthReq
	handlers map[string]func(w http.ResponseWriter, r *http.Request, body string)
	hits     map[string]int
}

func ctAuthServer(t *testing.T) *ctAuthMock {
	t.Helper()
	port := os.Getenv("ALMA_CT_AUTH_PORT")
	if port == "" {
		t.Skip("ALMA_CT_AUTH_PORT not set (run through contract.sh)")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil {
		t.Fatalf("auth mock: %v", err)
	}
	m := &ctAuthMock{handlers: map[string]func(http.ResponseWriter, *http.Request, string){}, hits: map[string]int{}}
	srv := &http.Server{Handler: m}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return m
}

func (m *ctAuthMock) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	key := r.Method + " " + r.URL.Path
	m.mu.Lock()
	m.reqs = append(m.reqs, ctAuthReq{r.Method, r.URL.EscapedPath(), r.URL.RawQuery, string(b), r.Header.Clone()})
	m.hits[key]++
	h := m.handlers[key]
	m.mu.Unlock()
	if h == nil {
		http.Error(w, `{"error":"no mock"}`, http.StatusNotFound)
		return
	}
	h(w, r, string(b))
}

func (m *ctAuthMock) on(method, path string, h func(w http.ResponseWriter, r *http.Request, body string)) {
	m.mu.Lock()
	m.handlers[method+" "+path] = h
	m.mu.Unlock()
}

func (m *ctAuthMock) json(method, path string, status int, v any) {
	m.on(method, path, func(w http.ResponseWriter, _ *http.Request, _ string) { ctAuthWrite(w, status, v) })
}

func ctAuthWrite(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	b, _ := json.Marshal(v)
	w.Write(b)
}

// take returns (and forgets) the requests seen so far, sorted when order
// is not part of the contract (concurrent policy calls).
func (m *ctAuthMock) take() []ctAuthReq {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := m.reqs
	m.reqs = nil
	return out
}

func (m *ctAuthMock) hitCount(method, path string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.hits[method+" "+path]
}

// Headers that belong to the HTTP stack, not to the service.
var ctAuthSkipHeader = map[string]bool{
	"Accept-Encoding": true, "Connection": true, "Content-Length": true,
	"Accept": true, "Accept-Language": true, "Sec-Fetch-Mode": true,
}

func (q ctAuthReq) String() string {
	var hs []string
	for k, v := range q.Header {
		if ctAuthSkipHeader[k] {
			continue
		}
		hs = append(hs, strings.ToLower(k)+"="+strings.Join(v, "|"))
	}
	sort.Strings(hs)
	s := q.Method + " " + q.Path
	if q.Query != "" {
		s += "?" + q.Query
	}
	s += " [" + strings.Join(hs, " ") + "]"
	if q.Body != "" {
		s += " " + q.Body
	}
	return s
}

var ctAuthNorm = []struct {
	re  *regexp.Regexp
	rep string
}{
	{regexp.MustCompile(`claude-cli/[0-9.]+`), "claude-cli/V"},
	{regexp.MustCompile(`\b1\d{12}(\.\d+)?\b`), "MS"},
	{regexp.MustCompile(`\b1\d{9}\b`), "S"},
}

func ctAuthNormalize(s string) string {
	for _, n := range ctAuthNorm {
		s = n.re.ReplaceAllString(s, n.rep)
	}
	return s
}

func TestAuthB16Flow(t *testing.T) {
	c := newClient(t)
	m := ctAuthServer(t)
	data := os.Getenv("ALMA_CT_DATA")
	home := filepath.Dir(data)
	var lines []string
	rec := func(what string, v any) {
		var s string
		switch x := v.(type) {
		case string:
			s = x
		case []byte:
			s = string(x)
		case *ctResp:
			s = fmt.Sprintf("%d %s", x.Status, x.Body)
		default:
			b, _ := json.Marshal(v)
			s = string(b)
		}
		lines = append(lines, ctAuthNormalize(what+": "+s))
	}
	recReqs := func(what string) {
		reqs := m.take()
		ss := make([]string, len(reqs))
		for i, q := range reqs {
			ss[i] = q.String()
		}
		if strings.HasSuffix(what, "(sorted)") {
			sort.Strings(ss)
		}
		for _, s := range ss {
			rec(what+" req", s)
		}
	}
	tokenFile := func() string {
		b, err := os.ReadFile(filepath.Join(data, ".claude_subscription_token"))
		if err != nil {
			return "missing"
		}
		return string(b)
	}
	t.Cleanup(func() { c.del("/api/claude-subscription/tokens") })
	c.del("/api/claude-subscription/tokens").Want(200)

	// ---- Claude subscription ----
	const tokenPath = "/platform.claude.com/v1/oauth/token"
	m.on("POST", tokenPath, func(w http.ResponseWriter, _ *http.Request, body string) {
		if strings.Contains(body, `"ct-bad"`) {
			ctAuthWrite(w, 400, map[string]any{"error": "invalid_grant"})
			return
		}
		ctAuthWrite(w, 200, map[string]any{"access_token": "ct-a2", "refresh_token": "ct-r2", "expires_in": 3600, "token_type": "Bearer", "scope": "user:inference user:profile"})
	})
	// An expired token: status refreshes it; the account uuid is kept.
	// route: POST /api/claude-subscription/tokens
	rec("save expired", c.post("/api/claude-subscription/tokens", map[string]any{
		"access_token": "ct-a1", "refresh_token": "ct-r1", "expires_at": 1000, "account_uuid": "acct-1",
	}))
	// route: GET /api/claude-subscription/status
	rec("status refresh", c.get("/api/claude-subscription/status"))
	recReqs("status refresh")
	rec("token file", tokenFile())

	// route: GET /api/claude-subscription/profile
	m.json("GET", "/api.anthropic.com/api/oauth/profile", 200, map[string]any{"account": map[string]any{"email_address": "ct@example.invalid", "display_name": "CT User"}})
	rec("profile", c.get("/api/claude-subscription/profile"))
	recReqs("profile")
	m.json("GET", "/api.anthropic.com/api/oauth/profile", 500, map[string]any{"error": "x"})
	rec("profile 500", c.get("/api/claude-subscription/profile"))
	m.take()

	usage := map[string]any{
		"five_hour":      map[string]any{"utilization": 12.5, "resets_at": "2026-01-02T03:04:05Z"},
		"seven_day":      map[string]any{"utilization": 40.49, "resets_at": nil},
		"seven_day_opus": nil,
		"extra_usage":    map[string]any{"is_enabled": true, "monthly_limit": 100, "used_credits": 3.5, "utilization": 3.5, "currency": "USD"},
	}
	const usagePath = "/api.anthropic.com/api/oauth/usage"
	m.json("GET", usagePath, 200, usage)
	// route: GET /api/claude-subscription/quota
	rec("quota", c.get("/api/claude-subscription/quota"))
	recReqs("quota")

	// 429 with Retry-After: the fetch layer's own retries, then one more
	// try after Retry-After+1 seconds.
	var first time.Time
	var fmu sync.Mutex
	m.on("GET", usagePath, func(w http.ResponseWriter, _ *http.Request, _ string) {
		fmu.Lock()
		if first.IsZero() {
			first = time.Now()
		}
		limited := time.Since(first) < 2800*time.Millisecond
		fmu.Unlock()
		if limited {
			w.Header().Set("Retry-After", "3")
			ctAuthWrite(w, 429, map[string]any{"error": "rate_limited"})
			return
		}
		ctAuthWrite(w, 200, map[string]any{"five_hour": map[string]any{"utilization": 1}, "extra_usage": map[string]any{"is_enabled": false}})
	})
	before := m.hitCount("GET", usagePath)
	rec("quota 429", c.get("/api/claude-subscription/quota"))
	rec("quota 429 hits", fmt.Sprint(m.hitCount("GET", usagePath)-before))
	m.take()
	m.json("GET", usagePath, 200, usage)

	// The Claude CLI's credentials win while they are fresh.
	cred := filepath.Join(home, ".claude", ".credentials.json")
	os.MkdirAll(filepath.Dir(cred), 0o755)
	t.Cleanup(func() { os.Remove(cred) })
	os.WriteFile(cred, []byte(fmt.Sprintf(`{"claudeAiOauth":{"accessToken":"cli-tok","expiresAt":%d,"subscriptionType":"max"}}`, time.Now().Add(time.Hour).UnixMilli())), 0o600)
	rec("quota cli", c.get("/api/claude-subscription/quota"))
	recReqs("quota cli")
	os.WriteFile(cred, []byte(fmt.Sprintf(`{"claudeAiOauth":{"accessToken":"cli-old","expiresAt":%d}}`, time.Now().UnixMilli())), 0o600)
	rec("quota cli expired", c.get("/api/claude-subscription/quota"))
	recReqs("quota cli expired")
	os.Remove(cred)

	// The model list, through the provider fetch (Node asks the service).
	m.on("GET", "/api.anthropic.com/v1/models", func(w http.ResponseWriter, r *http.Request, _ string) {
		if r.URL.Query().Get("after_id") == "" {
			ctAuthWrite(w, 200, map[string]any{"data": []any{
				map[string]any{"id": "claude-ct-a", "display_name": "CT A", "max_input_tokens": 1000, "max_tokens": 100},
				map[string]any{"id": "", "display_name": "no id"},
				map[string]any{"id": "claude-ct-b"},
			}, "has_more": true, "last_id": "claude ct/b+"})
			return
		}
		ctAuthWrite(w, 200, map[string]any{"data": []any{map[string]any{"id": "claude-ct-c", "display_name": "CT C"}}, "has_more": false, "last_id": "claude-ct-c"})
	})
	pid := uniq("ct-claudesub")
	c.post("/api/providers", map[string]any{"id": pid, "name": "CT sub", "type": "claude-subscription", "enabled": true}).Want(201)
	t.Cleanup(func() { c.del("/api/providers/" + esc(pid)) })
	// route: POST /api/providers/:id/models/fetch
	f := c.post("/api/providers/"+esc(pid)+"/models/fetch", map[string]any{})
	rec("sub models fetch", fmt.Sprintf("%d %v %s", f.Status, dig(f.JSON(), "data"), ctAuthModelNames(f)))
	recReqs("sub models")

	// A refused refresh signs out.
	c.post("/api/claude-subscription/tokens", map[string]any{"access_token": "ct-a3", "refresh_token": "ct-bad", "expires_in": 60}).Want(200)
	rec("status bad refresh", c.get("/api/claude-subscription/status"))
	recReqs("status bad refresh")
	rec("status after bad refresh", c.get("/api/claude-subscription/status"))
	rec("token file after bad refresh", tokenFile())
	rec("profile signed out", c.get("/api/claude-subscription/profile"))
	if q := m.take(); len(q) != 0 {
		t.Errorf("signed out profile reached the network: %v", q)
	}

	// ---- Copilot ----
	m.on("GET", "/api.github.com/user", func(w http.ResponseWriter, r *http.Request, _ string) {
		if r.Header.Get("Authorization") != "token gho_ct_user" {
			ctAuthWrite(w, 401, map[string]any{"message": "Bad credentials"})
			return
		}
		ctAuthWrite(w, 200, map[string]any{"login": "ct-gh-user", "avatar_url": "https://example.invalid/u.png", "id": 7})
	})
	t.Cleanup(func() {
		c.del("/api/copilot/accounts/ct-gh-user")
		c.del("/api/copilot/accounts/ct-gh-401")
	})
	// route: POST /api/copilot/accounts
	rec("copilot save no username", c.post("/api/copilot/accounts", map[string]any{"accessToken": "gho_ct_user"}))
	recReqs("copilot save")
	rec("copilot save bad token", c.post("/api/copilot/accounts", map[string]any{"accessToken": "gho_wrong"}))
	recReqs("copilot save bad")
	// route: GET /api/copilot/accounts
	rec("copilot account", ctCopilotAccount(c, "ct-gh-user"))
	acctDir := filepath.Join(data, ".copilot_accounts")
	if b, err := os.ReadFile(filepath.Join(acctDir, "ct-gh-user.token")); err == nil {
		rec("copilot token file", b)
	} else {
		ents, _ := os.ReadDir(data)
		var names []string
		for _, e := range ents {
			names = append(names, e.Name())
		}
		rec("copilot token file", fmt.Sprintf("missing; data has %v", names))
	}

	m.on("GET", "/api.github.com/copilot_internal/v2/token", func(w http.ResponseWriter, r *http.Request, _ string) {
		if r.Header.Get("Authorization") == "token gho_401" {
			ctAuthWrite(w, 401, map[string]any{"message": "Bad credentials"})
			return
		}
		ctAuthWrite(w, 200, map[string]any{"token": "cop-tok", "expires_at": time.Now().Add(time.Hour).Unix(), "refresh_in": 1500})
	})
	var policyOn sync.Mutex
	enabled := false
	m.on("POST", "/api.githubcopilot.com/models/gated model/policy", func(w http.ResponseWriter, _ *http.Request, _ string) {
		policyOn.Lock()
		enabled = true
		policyOn.Unlock()
		ctAuthWrite(w, 200, map[string]any{})
	})
	m.on("GET", "/api.githubcopilot.com/models", func(w http.ResponseWriter, _ *http.Request, _ string) {
		policyOn.Lock()
		state := "disabled"
		if enabled {
			state = "enabled"
		}
		policyOn.Unlock()
		chat := func(id, name, version string, extra map[string]any) map[string]any {
			o := map[string]any{"id": id, "name": name, "version": version, "model_picker_enabled": true,
				"capabilities": map[string]any{"type": "chat", "limits": map[string]any{"max_prompt_tokens": 1000}, "supports": map[string]any{"streaming": true}}}
			for k, v := range extra {
				o[k] = v
			}
			return o
		}
		ctAuthWrite(w, 200, map[string]any{"data": []any{
			chat("gpt-ct-1", "GPT CT", "gpt-ct-2025-01-01", nil),
			chat("gpt-ct-2", "GPT CT", "gpt-ct-2025-06-01", map[string]any{"supported_endpoints": []any{"/responses"}}),
			chat("gated model", "Gated", "1", map[string]any{"policy": map[string]any{"state": state}}),
			chat("hidden", "Hidden", "1", map[string]any{"model_picker_enabled": false}),
			chat("cat", "Cat", "1", map[string]any{"model_picker_enabled": false, "model_picker_category": "versatile"}),
			map[string]any{"id": "embed", "name": "Embed", "capabilities": map[string]any{"type": "embeddings"}},
		}})
	})
	cid := uniq("ct-copilot")
	c.post("/api/providers", map[string]any{"id": cid, "name": "CT copilot", "type": "copilot", "enabled": true, "copilotAccountId": "ct-gh-user"}).Want(201)
	t.Cleanup(func() { c.del("/api/providers/" + esc(cid)) })
	f = c.post("/api/providers/"+esc(cid)+"/models/fetch", map[string]any{})
	rec("copilot models fetch", fmt.Sprintf("%d %v %s", f.Status, dig(f.JSON(), "data"), ctAuthModelNames(f)))
	recReqs("copilot models")
	// The Copilot token is cached: a second fetch asks GitHub only for models.
	f = c.post("/api/providers/"+esc(cid)+"/models/fetch", map[string]any{})
	rec("copilot models fetch again", fmt.Sprintf("%d %v", f.Status, dig(f.JSON(), "data")))
	recReqs("copilot models again")

	// A revoked GitHub token removes its account (the first by id).
	c.post("/api/copilot/accounts", map[string]any{"accessToken": "gho_401", "username": "ct-gh-401"}).Want(200)
	c401 := uniq("ct-copilot401")
	c.post("/api/providers", map[string]any{"id": c401, "name": "CT copilot 401", "type": "copilot", "enabled": true, "copilotAccountId": "ct-gh-401"}).Want(201)
	t.Cleanup(func() { c.del("/api/providers/" + esc(c401)) })
	rec("copilot 401 fetch", c.post("/api/providers/"+esc(c401)+"/models/fetch", map[string]any{}))
	recReqs("copilot 401")
	rec("copilot 401 account", fmt.Sprint(ctCopilotAccount(c, "ct-gh-401")))
	// POST /api/providers drops copilotAccountId, so these providers have
	// none: the fetch uses the first account (getToken), by id order —
	// ct-gh-401 above, ct-gh-user here.
	cnone := uniq("ct-copilotnone")
	pr := c.post("/api/providers", map[string]any{"id": cnone, "name": "CT copilot none", "type": "copilot", "enabled": true, "copilotAccountId": "ct-gh-none"}).Want(201).Obj()
	t.Cleanup(func() { c.del("/api/providers/" + esc(cnone)) })
	rec("copilot none provider account", fmt.Sprint(pr["copilotAccountId"]))
	f = c.post("/api/providers/"+esc(cnone)+"/models/fetch", map[string]any{})
	rec("copilot none fetch", fmt.Sprintf("%d %v", f.Status, dig(f.JSON(), "data")))
	recReqs("copilot none")

	got := strings.Join(lines, "\n") + "\n"
	golden := filepath.Join("testdata", "auth-b16.golden.txt")
	want, _ := os.ReadFile(golden)
	if got == string(want) {
		return
	}
	wl := strings.Split(string(want), "\n")
	gl := strings.Split(got, "\n")
	for i := 0; i < len(gl) || i < len(wl); i++ {
		var g, w string
		if i < len(gl) {
			g = gl[i]
		}
		if i < len(wl) {
			w = wl[i]
		}
		if g != w {
			t.Errorf("line %d:\n got %.2000s\nwant %.2000s", i+1, g, w)
			break
		}
	}
	t.Fatalf("differs from %s; got:\n%s", golden, got)
}

func ctAuthModelNames(r *ctResp) string {
	var out []string
	ms, _ := dig(r.JSON(), "models").([]any)
	for _, x := range ms {
		out = append(out, str(dig(x, "id"))+"="+str(dig(x, "name")))
	}
	return strings.Join(out, ",")
}
