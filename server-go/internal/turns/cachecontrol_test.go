package turns

import (
	"context"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/store"
)

// ccUpstream is a fake fetch: refuse answers a request (its body) with a
// status and text, or 0 for a 200.
type ccUpstream struct {
	mu     sync.Mutex
	bodies []string
	refuse func(body string) (int, string)
}

func (u *ccUpstream) fetch(req *http.Request) (*http.Response, error) {
	var b []byte
	if req.Body != nil {
		b, _ = io.ReadAll(req.Body)
	}
	u.mu.Lock()
	u.bodies = append(u.bodies, string(b))
	u.mu.Unlock()
	st, text := 0, ""
	if u.refuse != nil {
		st, text = u.refuse(string(b))
	}
	if st == 0 {
		sse := `data: {"id":"c1","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}` + "\n\ndata: [DONE]\n\n"
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(sse)), Request: req}, nil
	}
	return &http.Response{StatusCode: st, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(text)), Request: req}, nil
}

func (u *ccUpstream) got() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]string(nil), u.bodies...)
}

const ccRefusal = `{"detail":[{"type":"extra_forbidden","loc":["body","messages",0,"system","cache_control"],"msg":"Extra inputs are not permitted"}]}`

func ccPost(t *testing.T, f func(*http.Request) (*http.Response, error), url, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	res, err := f(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func TestCacheControlFallback(t *testing.T) {
	resetCacheControlRefusals()
	t.Cleanup(resetCacheControlRefusals)
	marked := `{"model":"m","messages":[{"role":"system","content":"S","cache_control":{"type":"ephemeral"}},{"role":"user","content":[{"type":"text","text":"a"},{"type":"text","text":"b","cache_control":{"type":"ephemeral"}}]},[1],null,"x"],"stream":true}`
	stripped := `{"model":"m","messages":[{"role":"system","content":"S"},{"role":"user","content":[{"type":"text","text":"a"},{"type":"text","text":"b"}]},[1],null,"x"],"stream":true}`
	refuseMarked := func(body string) (int, string) {
		if strings.Contains(body, "cache_control") {
			return 422, ccRefusal
		}
		return 0, ""
	}

	t.Run("refused, then never sent", func(t *testing.T) {
		u := &ccUpstream{refuse: refuseMarked}
		f := CacheControlFallback(u.fetch)
		if st, _ := ccPost(t, f, "http://a.invalid/v1/chat/completions", marked); st != 200 {
			t.Fatalf("status %d", st)
		}
		if b := u.got(); len(b) != 2 || b[0] != marked || b[1] != stripped {
			t.Fatalf("bodies %q", b)
		}
		ccPost(t, f, "http://a.invalid/v1/chat/completions", marked)
		if b := u.got(); len(b) != 3 || b[2] != stripped {
			t.Fatalf("refused endpoint got the marker again: %q", b)
		}
		// Nothing to strip: the body goes as it is (not re-serialized).
		plain := `{"model":"m", "messages":[{"role":"user","content":"x"}]}`
		ccPost(t, f, "http://a.invalid/v1/chat/completions", plain)
		if b := u.got(); len(b) != 4 || b[3] != plain {
			t.Fatalf("plain body changed: %q", b[3])
		}
		// Another model, another URL: still marked.
		ccPost(t, f, "http://a.invalid/v1/chat/completions", strings.Replace(marked, `"model":"m"`, `"model":"m2"`, 1))
		ccPost(t, f, "http://b.invalid/v1/chat/completions", marked)
		if b := u.got(); len(b) != 8 || !strings.Contains(b[4], "cache_control") || !strings.Contains(b[6], "cache_control") {
			t.Fatalf("other endpoints lost the marker before they refused it: %q", b[4:])
		}
	})

	t.Run("answers that are not a refusal", func(t *testing.T) {
		for _, c := range []struct {
			name   string
			status int
			text   string
		}{
			{"4xx not naming it", 400, `{"error":{"message":"Extra inputs are not permitted"}}`},
			{"5xx naming it", 500, `{"error":{"message":"cache_control broke us"}}`},
			{"3xx naming it", 307, `cache_control`},
		} {
			u := &ccUpstream{refuse: func(string) (int, string) { return c.status, c.text }}
			url := "http://" + strings.ReplaceAll(c.name, " ", "-") + ".invalid/v1/chat/completions"
			st, text := ccPost(t, CacheControlFallback(u.fetch), url, marked)
			if st != c.status || text != c.text {
				t.Errorf("%s: answer %d %q", c.name, st, text)
			}
			if b := u.got(); len(b) != 1 {
				t.Errorf("%s: %d requests", c.name, len(b))
			}
			// Not remembered: the next request still carries it.
			ccPost(t, CacheControlFallback(u.fetch), url, marked)
			if b := u.got(); len(b) != 2 || b[1] != marked {
				t.Errorf("%s: remembered a refusal: %q", c.name, b)
			}
		}
	})

	t.Run("a refusal naming it, no marker to strip", func(t *testing.T) {
		u := &ccUpstream{refuse: func(string) (int, string) { return 400, `cache_control` }}
		body := `{"model":"m","messages":[{"role":"user","content":"x"}]}`
		st, text := ccPost(t, CacheControlFallback(u.fetch), "http://c.invalid/v1/chat/completions", body)
		if st != 400 || text != "cache_control" || len(u.got()) != 1 {
			t.Fatalf("%d %q %d", st, text, len(u.got()))
		}
	})

	t.Run("bodies it leaves alone", func(t *testing.T) {
		for _, body := range []string{`not json`, `null`, `[1]`, `{"model":"m"}`, `{"messages":{"cache_control":1}}`} {
			u := &ccUpstream{refuse: func(string) (int, string) { return 400, "cache_control" }}
			st, _ := ccPost(t, CacheControlFallback(u.fetch), "http://d.invalid/v1/chat/completions", body)
			if b := u.got(); st != 400 || len(b) != 1 || b[0] != body {
				t.Errorf("%s: %d %q", body, st, b)
			}
		}
		// No body at all.
		u := &ccUpstream{}
		req, _ := http.NewRequest(http.MethodGet, "http://d.invalid/v1/models", nil)
		if res, err := CacheControlFallback(u.fetch)(req); err != nil || res.StatusCode != 200 {
			t.Fatal(res, err)
		}
	})
}

// TestCacheControlFallbackWiring: the custom provider's chat model (server.ts
// getAIModel), a subagent's raw custom model (ai-model.ts getRawAIModel) and
// a plugin's openai-compatible model (getAIModelForPluginProvider) send the
// request again without cache_control when it is refused, and never again.
func TestCacheControlFallbackWiring(t *testing.T) {
	resetCacheControlRefusals()
	t.Cleanup(resetCacheControlRefusals)
	db, err := store.Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`create table "providers" ("id" text primary key, "name" text, "api_key" text, "base_url" text, "custom_headers" text, "use_max_completion_tokens" integer, "is_response_api" integer, "api_format" text, "available_models" text)`); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"chat", "raw"} {
		if _, err := db.Exec(`insert into "providers" ("id","name","api_key","base_url") values (?,?,?,?)`, id, "CT", "sk", "http://"+id+".invalid/v1"); err != nil {
			t.Fatal(err)
		}
	}
	r := New(newFakeBridge(), func() *sqlDB { return db }, &fakeThreads{})
	key := "k"
	prompt := provider.Prompt{
		{Role: provider.RoleSystem, System: "S", ProviderOptions: mergeCacheProviderOptions(nil)},
		{Role: provider.RoleUser, Content: []provider.Part{{Type: provider.PartText, Text: "hi", ProviderOptions: mergeCacheProviderOptions(nil)}}},
	}
	for _, c := range []struct {
		name  string
		model func(fetch func(*http.Request) (*http.Response, error)) (provider.LanguageModel, error)
	}{
		{"custom chat", func(f func(*http.Request) (*http.Response, error)) (provider.LanguageModel, error) {
			p := &nodebridge.TurnPrepareResponse{ProviderID: "chat", ModelID: "m", Provider: &nodebridge.TurnProvider{Type: "custom"}}
			return r.dbModelWith(p, f, func(string, string) string { return "" })
		}},
		{"raw custom", func(f func(*http.Request) (*http.Response, error)) (provider.LanguageModel, error) {
			p := &nodebridge.TurnPrepareResponse{ProviderID: "raw", ModelID: "m", Provider: &nodebridge.TurnProvider{Type: "custom"}, CustomRaw: true}
			return r.dbModelWith(p, f, func(string, string) string { return "" })
		}},
		{"plugin openai-compatible", func(f func(*http.Request) (*http.Response, error)) (provider.LanguageModel, error) {
			p := &nodebridge.TurnPrepareResponse{ProviderID: "plugin:x:y", ModelID: "m", Plugin: &nodebridge.TurnPlugin{SDKType: "openai-compatible", APIKey: &key, BaseURL: "http://plugin.invalid/v1"}}
			return pluginModel(p, f)
		}},
	} {
		u := &ccUpstream{refuse: func(body string) (int, string) {
			if strings.Contains(body, "cache_control") {
				return 422, ccRefusal
			}
			return 0, ""
		}}
		m, err := c.model(u.fetch)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		for range 2 {
			res, err := m.DoStream(context.Background(), provider.CallOptions{Prompt: prompt})
			if err != nil {
				t.Fatalf("%s: %v", c.name, err)
			}
			for range res.Stream {
			}
		}
		b := u.got()
		if len(b) != 3 || !strings.Contains(b[0], `"cache_control":{"type":"ephemeral"}`) || strings.Contains(b[1], "cache_control") || strings.Contains(b[2], "cache_control") {
			t.Errorf("%s: bodies %q", c.name, b)
			continue
		}
		if got, want := b[1], strings.ReplaceAll(b[0], `,"cache_control":{"type":"ephemeral"}`, ""); got != want {
			t.Errorf("%s: retry is not the request without the marker:\n%s\n%s", c.name, got, want)
		}
	}
}

// TestCacheControlRefusedInStream: Magpie, keeping the connection alive,
// sends Mistral's 422 as the first event of a 200 stream (Discord: dalek).
func TestCacheControlRefusedInStream(t *testing.T) {
	resetCacheControlRefusals()
	t.Cleanup(resetCacheControlRefusals)
	var bodies []string
	f := CacheControlFallback(func(req *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(req.Body)
		bodies = append(bodies, string(b))
		sse := ": keep-alive\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n"
		if strings.Contains(string(b), "cache_control") && !strings.Contains(string(b), "takes-it") {
			sse = ": keep-alive\n\ndata: {\"error\":{\"message\":\"Remote magpie: Mistral: " + strings.ReplaceAll(ccRefusal, `"`, `\"`) + " (HTTP 422)\",\"type\":\"api_error\"}}\n\n"
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(sse)), Request: req}, nil
	})
	body := func(model string) string {
		return `{"model":"` + model + `","messages":[{"role":"system","content":"s","cache_control":{"type":"ephemeral"}},{"role":"user","content":[{"type":"text","text":"hi","cache_control":{"type":"ephemeral"}}]}]}`
	}
	st, text := ccPost(t, f, "https://gw.example/v1/chat/completions", body("m"))
	if st != 200 || len(bodies) != 2 || strings.Contains(bodies[1], "cache_control") || !strings.Contains(text, `"content":"ok"`) {
		t.Fatalf("refused in stream: status %d, %d requests, last %q, answer %q", st, len(bodies), bodies[len(bodies)-1], text)
	}
	// a stream that answers is handed back whole, the marker kept
	bodies = nil
	_, text = ccPost(t, f, "https://gw.example/v1/chat/completions", body("takes-it"))
	if len(bodies) != 1 || !strings.Contains(bodies[0], "cache_control") || !strings.HasPrefix(text, ": keep-alive\n\ndata: {\"choices\"") || !strings.HasSuffix(text, "[DONE]\n\n") {
		t.Fatalf("answering stream: %d requests, answer %q", len(bodies), text)
	}
}
