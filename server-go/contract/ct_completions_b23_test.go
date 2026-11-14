//go:build contract

package contract

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// B23 (PLAN.md "B23 design"): POST /api/chat/completions, the slice the Go
// server serves. One golden for node, go and go-proxy: the status, the
// headers chatCompletions sets, the body (chunk ids and timestamps
// normalized) and the upstream request the provider received. In go mode
// the server log must show which requests Go served ("[completions] …
// served in Go") — exactly the ones Node's prepare hands over.

var (
	b23ChunkID = regexp.MustCompile(`"id":"chatcmpl-\d+"`)
	b23Created = regexp.MustCompile(`"created":\d+`)
)

func b23NormBody(b []byte) string {
	s := b23ChunkID.ReplaceAllString(string(b), `"id":"chatcmpl-<ms>"`)
	return b23Created.ReplaceAllString(s, `"created":<s>`)
}

// b23ServedInGo counts the Go server's "served in Go" log lines.
func b23ServedInGo(t *testing.T) int {
	t.Helper()
	data := os.Getenv("ALMA_CT_DATA")
	if data == "" {
		return 0
	}
	b, err := os.ReadFile(filepath.Join(filepath.Dir(data), "server.log"))
	if err != nil {
		t.Fatalf("server log: %v", err)
	}
	return bytes.Count(b, []byte(" served in Go (stream="))
}

type b23Comp struct {
	t     *testing.T
	c     *ctClient
	llm   *mockllm.Server
	lines []string
	// seen is how many upstream requests earlier calls already recorded
	// (mockllm.Reset would also drop the default reply).
	seen int
}

func (r *b23Comp) mark() { r.seen = len(r.llm.Requests()) }

func (r *b23Comp) line(s string) { r.lines = append(r.lines, s) }

// Connection is left out: it belongs to the HTTP stack (ct_auth_b16), and
// the go-proxy's reverse proxy drops it as hop-by-hop on every route.
var b23Headers = []string{"Content-Type", "Cache-Control", "Access-Control-Allow-Origin", "Access-Control-Allow-Headers", "X-Powered-By"}

var b23UpstreamHeaders = []string{"Authorization", "X-Api-Key", "Anthropic-Version", "Anthropic-Beta", "Content-Type"}

// call posts body and records the response and the upstream requests.
// goServes says whether Node's prepare hands the request to Go.
func (r *b23Comp) call(name string, body any, goServes bool) *ctResp {
	r.t.Helper()
	before := b23ServedInGo(r.t)
	r.mark()
	resp := r.c.post("/api/chat/completions", body)
	r.record(name, resp)
	r.checkServed(name, before, goServes)
	return resp
}

func (r *b23Comp) checkServed(name string, before int, goServes bool) {
	r.t.Helper()
	want := 0
	if goServes && ctServer() == "go" {
		want = 1
	}
	if got := b23ServedInGo(r.t) - before; got != want {
		r.t.Errorf("%s: served in Go %d times, want %d (mode %s)", name, got, want, ctServer())
	}
}

func (r *b23Comp) record(name string, resp *ctResp) {
	r.line("== " + name)
	r.line("status " + b23Itoa(resp.Status))
	for _, h := range b23Headers {
		if v := resp.Header.Get(h); v != "" {
			r.line("header " + h + ": " + v)
		}
	}
	if resp.Header.Get("ETag") != "" {
		r.line("header ETag: <set>")
	}
	for _, l := range strings.Split(strings.TrimRight(b23NormBody(resp.Body), "\n"), "\n") {
		if l != "" {
			r.line("body " + l)
		}
	}
	r.upstream()
}

func (r *b23Comp) upstream() {
	reqs := r.llm.Requests()
	for _, q := range reqs[min(r.seen, len(reqs)):] {
		if !q.IsGeneration() {
			continue
		}
		r.line("upstream " + q.Method + " " + q.Path)
		for _, h := range b23UpstreamHeaders {
			if v := q.Header.Get(h); v != "" {
				r.line("upstream header " + h + ": " + v)
			}
		}
		if q.JSON != nil {
			b, _ := json.Marshal(q.JSON) // sorted keys
			r.line("upstream body " + string(b))
		}
	}
}

func b23Itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

// b23ProviderWith is ctProvider with extra provider fields.
func b23ProviderWith(t *testing.T, c *ctClient, llm *mockllm.Server, typ, model string, extra map[string]any) string {
	t.Helper()
	id := uniq("ct-b23-" + typ)
	body := map[string]any{"id": id, "name": "CT B23 " + typ, "type": typ, "apiKey": "ct-key", "baseURL": llm.URL + "/v1",
		"enabled": true, "models": []string{model}}
	for k, v := range extra {
		body[k] = v
	}
	c.post("/api/providers", body).Want(201)
	t.Cleanup(func() { c.del("/api/providers/" + esc(id)) })
	return id + ":" + model
}

func b23History(last string) []any {
	return []any{
		map[string]any{"id": "s1", "role": "system", "parts": []any{map[string]any{"type": "text", "text": "Be brief."}}},
		map[string]any{"id": "u1", "role": "user", "parts": []any{map[string]any{"type": "text", "text": "first question"}}},
		map[string]any{"id": "a1", "role": "assistant", "parts": []any{map[string]any{"type": "text", "text": "first answer"}}},
		map[string]any{"id": "u2", "role": "user", "parts": []any{map[string]any{"type": "text", "text": last}}},
	}
}

func TestCtCompletionsB23(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	r := &b23Comp{t: t, c: c, llm: llm}
	custom := b23ProviderWith(t, c, llm, "custom", "mock-b23-chat", map[string]any{"apiFormat": "openai-chat"})
	openaiM := b23ProviderWith(t, c, llm, "openai", "mock-b23-openai", nil)
	anthropicM := b23ProviderWith(t, c, llm, "anthropic", "mock-b23-anthropic", nil)
	customAnthropic := b23ProviderWith(t, c, llm, "custom", "mock-b23-ca", map[string]any{"apiFormat": "anthropic"})
	customResponses := b23ProviderWith(t, c, llm, "custom", "mock-b23-cr", map[string]any{"apiFormat": "openai-responses"})
	llm.SetDefault(mockllm.Reply{Text: "alpha beta gamma", ChunkSize: 6, Usage: &mockllm.Usage{Input: 9, Output: 3}})

	// route: POST /api/chat/completions
	for _, m := range []struct{ name, model string }{
		{"custom openai-chat", custom}, {"openai", openaiM}, {"anthropic", anthropicM},
		{"custom anthropic", customAnthropic}, {"custom openai-responses", customResponses},
	} {
		r.call(m.name+" stream", map[string]any{"model": m.model, "messages": b23History("ct-b23 stream")}, true)
		r.call(m.name+" non-stream", map[string]any{"model": m.model, "stream": false, "messages": b23History("ct-b23 once")}, true)
	}
	// stream is read as chatCompletions reads it: `if (stream)`.
	r.call("stream 0 is non-stream", map[string]any{"model": custom, "stream": 0, "messages": userMsgs("ct-b23 zero")}, true)
	r.call("stream \"no\" streams", map[string]any{"model": custom, "stream": "no", "messages": userMsgs("ct-b23 str")}, true)
	r.call("empty tools", map[string]any{"model": custom, "tools": []any{}, "stream": false, "messages": userMsgs("ct-b23 et")}, true)
	r.call("model not enabled", map[string]any{"model": strings.SplitN(custom, ":", 2)[0] + ":mock-b23-other", "stream": false,
		"messages": userMsgs("ct-b23 other")}, true)

	// Upstream errors (400: no retry).
	llm.SetDefault(mockllm.Reply{Status: 400, ErrorMessage: "ct-b23 refused"})
	r.call("upstream error stream", map[string]any{"model": custom, "messages": userMsgs("ct-b23 e1")}, true)
	r.call("upstream error non-stream", map[string]any{"model": custom, "stream": false, "messages": userMsgs("ct-b23 e2")}, true)
	r.call("upstream error anthropic non-stream", map[string]any{"model": anthropicM, "stream": false, "messages": userMsgs("ct-b23 e3")}, true)
	llm.SetDefault(mockllm.Reply{Text: "plain", Usage: &mockllm.Usage{Input: 2, Output: 1}})

	// Node's: validation, tools, non-text parts, other bodies. (A Gemini
	// model name is kept in Node too — go-completions-bridge.test.ts; its
	// supportsImageOutput lookup is left out of a black-box run.)
	r.call("no messages", map[string]any{"model": custom}, false)
	r.call("no model", map[string]any{"messages": userMsgs("x")}, false)
	r.call("bad model", map[string]any{"model": "nocolon", "messages": userMsgs("x")}, false)
	r.call("unknown provider", map[string]any{"model": "ct-b23-none:m", "messages": userMsgs("x")}, false)
	r.call("tools", map[string]any{"model": custom, "stream": false, "tools": []any{"Read"}, "messages": userMsgs("ct-b23 tools")}, false)
	r.call("file part", map[string]any{"model": custom, "stream": false, "messages": []any{map[string]any{"id": "f1", "role": "user",
		"parts": []any{map[string]any{"type": "text", "text": "read this"},
			map[string]any{"type": "file", "mediaType": "text/plain", "filename": "a.txt", "url": "data:text/plain;base64,aGVsbG8="}}}}}, false)
	r.call("content without parts", map[string]any{"model": custom, "stream": false,
		"messages": []any{map[string]any{"role": "user", "content": "ct-b23 content"}}}, false)
	before := b23ServedInGo(t)
	r.mark()
	r.record("text/plain body", c.post("/api/chat/completions", strings.NewReader(`{"model":"`+custom+`"}`)))
	r.checkServed("text/plain body", before, false)

	b23Abort(t, r, custom)
	goldenCompare(t, "completions-b23.golden.txt", r.lines)
}

// b23Abort: the client goes away after the first text chunk. Node's handler
// has no abort signal, so the upstream call runs to its end; the next
// request is served normally.
func b23Abort(t *testing.T, r *b23Comp, model string) {
	llm := r.llm
	r.mark()
	llm.SetDefault(mockllm.Reply{Text: "slow one two three four", ChunkSize: 4, Delay: 150 * time.Millisecond})
	before := b23ServedInGo(t)
	ctx, cancel := context.WithCancel(context.Background())
	buf, _ := json.Marshal(map[string]any{"model": model, "messages": userMsgs("ct-b23 abort")})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, ctBase+"/api/chat/completions", bytes.NewReader(buf))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(resp.Body)
	first := ""
	for sc.Scan() {
		if strings.Contains(sc.Text(), `"delta":{"content":"slow"}`) {
			first = b23NormBody([]byte(sc.Text()))
			break
		}
	}
	cancel()
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	r.line("== abort mid-stream")
	r.line("status " + b23Itoa(resp.StatusCode))
	r.line("first " + first)
	// The upstream stream runs to its end (6 chunks, 150 ms apart) whoever
	// serves it; one request, no retry.
	time.Sleep(1500 * time.Millisecond)
	r.upstream()
	r.checkServed("abort", before, true)
	llm.SetDefault(mockllm.Reply{Text: "after abort"})
	r.call("after abort", map[string]any{"model": model, "stream": false, "messages": userMsgs("ct-b23 after")}, true)
}
