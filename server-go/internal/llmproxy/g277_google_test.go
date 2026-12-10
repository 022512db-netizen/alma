package llmproxy

import (
	"context"
	"errors"
	"io"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/providers"
)

// testdata/g277_google.json is Node's handleAnthropicApiViaGoogle (vitest,
// globalThis.fetch faked to record the request and answer each case's
// upstream text in 37-byte chunks) behind resolveProxyRoute's options for a
// Google provider at https://g.example.invalid/v1beta/; its msg_ and toolu_
// ids are written msg_ID and toolu_ID.

var g277IDs = regexp.MustCompile(`(msg|toolu)_[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// g277Chunks reads s n bytes at a time, as the fixture's fake fetch sent it.
type g277Chunks struct {
	s string
	n int
}

func (c *g277Chunks) Read(p []byte) (int, error) {
	if c.s == "" {
		return 0, io.EOF
	}
	k := min(c.n, len(c.s), len(p))
	copy(p, c.s[:k])
	c.s = c.s[k:]
	return k, nil
}

func (c *g277Chunks) Close() error { return nil }

func g277Env(t *testing.T) *g271Env {
	e := newG271Env(t, "https://g.example.invalid/v1beta/")
	e.row.Set("type", "google")
	return e
}

func g277Svc(e *g271Env, f *fakeFetch) (*Service, *fakeBridge) {
	b := &fakeBridge{}
	s, _ := newSvc(b, f)
	s.Prepare = e.preparer()
	return s, b
}

// TestG277GoogleMirrorsNode: the Gemini request Go sends and the Messages
// answer it writes back are Node's.
func TestG277GoogleMirrorsNode(t *testing.T) {
	raw, err := os.ReadFile("testdata/g277_google.json")
	if err != nil {
		t.Fatal(err)
	}
	fx := g271Obj(t, string(raw))
	cases, _ := fx.Val("cases").([]any)
	if len(cases) != 13 {
		t.Fatalf("cases: %d", len(cases))
	}
	for _, cv := range cases {
		c, _ := jsonx.AsObject(cv)
		name := c.Val("name").(string)
		up, _ := jsonx.AsObject(c.Val("upstream"))
		f := &fakeFetch{bare: []reply{{status: int(up.Val("status").(float64)), body: &g277Chunks{s: up.Val("text").(string), n: 37}}}}
		s, b := g277Svc(g277Env(t), f)
		rec, err := serve(t, s, "/anthropic-proxy/p1/v1/messages", c.Val("body").(string))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if len(b.prepIn) != 0 {
			t.Errorf("%s: Node prepare %q", name, b.prepIn)
		}
		if len(f.sent) != 1 {
			t.Errorf("%s: sent %d", name, len(f.sent))
			continue
		}
		want, _ := jsonx.AsObject(c.Val("fetch"))
		sent := f.sent[0]
		var hs []any
		for _, h := range sent.Headers {
			hs = append(hs, []any{h[0], h[1]})
		}
		if sent.URL != want.Val("url") || jsonx.MarshalString(hs) != jsonx.MarshalString(want.Val("headers")) {
			t.Errorf("%s: sent %s %v", name, sent.URL, hs)
		}
		if string(sent.Body) != want.Val("body") {
			t.Errorf("%s: body\n got %s\nwant %s", name, sent.Body, want.Val("body"))
		}
		if rec.Code != int(c.Val("status").(float64)) || !strings.HasPrefix(rec.Header().Get("Content-Type"), c.Val("contentType").(string)) {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Header().Get("Content-Type"))
		}
		got := g277IDs.ReplaceAllString(rec.Body.String(), "${1}_ID")
		if got != c.Val("out") {
			t.Errorf("%s: answer\n got %s\nwant %s", name, got, c.Val("out"))
		}
	}
}

// TestG277GoogleEdges: what stays Node's, and the fetch failures.
func TestG277GoogleEdges(t *testing.T) {
	const ok = `{"model":"gemini-x","max_tokens":10,"messages":[{"role":"user","content":"hi"}],"stream":true}`
	ctx := context.Background()
	for _, c := range []struct {
		name string
		body string
		set  func(e *g271Env)
	}{
		{"model path", `{"model":"a/../b","max_tokens":10,"messages":[]}`, nil},
		{"model query", `{"model":"a?b","max_tokens":10,"messages":[]}`, nil},
		{"model upper host", ok, func(e *g271Env) { e.row.Set("baseURL", "https://G.example.invalid/v1beta") }},
		{"proto schema", `{"model":"m","max_tokens":1,"messages":[],"tools":[{"name":"t","input_schema":{"properties":{"__proto__":{"type":"string"}}}}]}`, nil},
		{"proto nested", `{"model":"m","max_tokens":1,"messages":[],"tools":[{"name":"t","input_schema":{"items":{"anyOf":[{"properties":{"__proto__":{}}}]}}}]}`, nil},
	} {
		e := g277Env(t)
		if c.set != nil {
			c.set(e)
		}
		s := &Service{Prepare: e.preparer()}
		if got := s.prepareAnthropic(ctx, "p1", g271Obj(t, c.body)); got != nil {
			t.Errorf("%s: Go answered %v", c.name, got)
		}
	}

	// No base URL: Google's own.
	e := g277Env(t)
	e.row.Set("baseURL", "")
	s := &Service{Prepare: e.preparer()}
	got := s.prepareAnthropic(ctx, "p1", g271Obj(t, ok))
	if u := jsonx.MarshalString(got.Val("request")); !strings.Contains(u, `"url":"https://generativelanguage.googleapis.com/v1beta/models/gemini-x:streamGenerateContent?alt=sse"`) {
		t.Errorf("default base: %s", u)
	}
	// Proxying logs as Node does.
	if want := "[Google Anthropic Proxy] Model: gemini-x, Stream: true"; !strings.Contains(strings.Join(e.logs, "\n"), want) {
		t.Errorf("logs %q", e.logs)
	}

	// No key: resolveProxyRoute's 401, as for every provider.
	e = g277Env(t)
	e.row.Set("apiKey", "")
	s = &Service{Prepare: e.preparer()}
	if got := s.prepareAnthropic(ctx, "p1", g271Obj(t, ok)); got == nil || got.Val("status") != 401.0 {
		t.Errorf("no key: %v", got)
	}

	// The fetch failing: an error event after the stream opened, Node's message.
	f := &fakeFetch{bare: []reply{{err: errors.New("dial tcp: boom")}}}
	s, b := g277Svc(g277Env(t), f)
	rec, err := serve(t, s, "/anthropic-proxy/p1/v1/messages", ok)
	if err != nil || len(b.prepIn) != 0 || !strings.Contains(rec.Body.String(), `"type":"error","error":{"type":"api_error","message":"dial tcp: boom"}`) {
		t.Errorf("fetch error: %v %s", err, rec.Body.String())
	}
	// A 204: message_start, then "No response body".
	f = &fakeFetch{bare: []reply{{status: 204, body: body("")}}}
	s, _ = g277Svc(g277Env(t), f)
	rec, _ = serve(t, s, "/anthropic-proxy/p1/v1/messages", ok)
	if ev := eventTypes(t, rec.Body.String()); strings.Join(ev, ",") != "message_start,error" || !strings.Contains(rec.Body.String(), "No response body") {
		t.Errorf("204: %v %s", ev, rec.Body.String())
	}

	// A preflight refusal leaves the request to Node.
	f = &fakeFetch{preflight: errors.New("unported")}
	s, _ = g277Svc(g277Env(t), f)
	if _, err := serve(t, s, "/anthropic-proxy/p1/v1/messages", ok); !errors.Is(err, httpx.ErrDefer) || len(f.sent) != 0 {
		t.Errorf("preflight: %v", err)
	}

	// The kill switch: Node's, as before.
	t.Setenv("ALMA_NODE_PROXY_GOOGLE", "1")
	s = &Service{Prepare: g277Env(t).preparer()}
	if got := s.prepareAnthropic(ctx, "p1", g271Obj(t, ok)); got != nil {
		t.Errorf("kill switch: Go answered %v", got)
	}
}

// TestG277GoogleAbort: a client gone mid-stream ends it with Node's abort
// message, no message_delta.
func TestG277GoogleAbort(t *testing.T) {
	pr, pw := io.Pipe()
	f := &fakeFetch{bare: []reply{{status: 200, body: pr}}}
	s, _ := g277Svc(g277Env(t), f)
	ctx, cancel := context.WithCancel(context.Background())
	c := &conv{svc: s, ctx: ctx}
	var events []string
	done := make(chan error, 1)
	go func() {
		done <- c.googleStream("m", "msg_1", providers.StreamRequest{URL: "https://g.example.invalid/x"}, func(ev *jsonx.Object) {
			events = append(events, ev.Val("type").(string))
			if ev.Val("type") == "content_block_delta" {
				cancel()
			}
		})
	}()
	pw.Write([]byte("data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"a\"}]}}]}\n\n"))
	err := <-done
	pw.Close()
	if err == nil || err.Error() != abortedMessage || strings.Join(events, ",") != "message_start,content_block_start,content_block_delta" {
		t.Errorf("abort: %v %v", err, events)
	}
}
