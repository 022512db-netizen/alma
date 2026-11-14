//go:build contract

package contract

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// TestCtProxyB36 records the Responses and Anthropic proxies' answers in
// node mode (CT_UPDATE_GOLDEN=1); go, go-proxy and TURNS must match them
// byte for byte. Each scenario records the client's status, headers and
// body (ids and timestamps normalized) and what reached the loopback
// upstream (path, auth, the SDK's retry count, the body), so the request
// shaping is compared too, not only the answer.
//
// It includes B36's two fixes: an upstream stream that ends without a
// finish reason (cut short, or cleanly closed early) is an error in the
// protocol's own form, never a success terminator; and in-stream upstream
// errors stay errors. TestCtProxyB36Disconnect covers the other fix, a
// client hang-up cancelling the upstream request.
func TestCtProxyB36(t *testing.T) {
	// route: POST /proxy/:providerId/v1/responses
	// route: POST /proxy/:providerId/responses
	// route: POST /anthropic-proxy/:providerId/v1/messages
	c := newClient(t)
	llm := ctLLM(t)
	p, _ := ctProvider(t, c, llm, "custom")
	pid := str(p["id"])
	rec := &b32Rec{}
	rec.repl = append(rec.repl, pid, "<PID>", llm.URL, "<LLM>")

	ck := newClient(t)
	ck.hdr.Set("Authorization", "Bearer ct-key")
	resp := "/proxy/" + esc(pid) + "/v1/responses"
	anth := "/anthropic-proxy/" + esc(pid) + "/v1/messages"

	run := func(label string, cl *ctClient, path, body string, replies ...mockllm.Reply) {
		t.Helper()
		llm.Reset()
		llm.Enqueue(replies...)
		res := cl.post(path, json.RawMessage(body))
		b36Record(rec, label, res, llm.Requests())
	}

	// ---- errors answered before any upstream call ------------------------
	missing := uniq("ct-noprov")
	rec.repl = append(rec.repl, missing, "<MISSING>")
	run("responses unknown provider", ck, "/proxy/"+missing+"/responses", `{"model":"m","input":"hi"}`)
	run("responses no key", c, resp, `{"model":"m","input":"hi"}`)
	run("responses bad temperature", ck, resp, `{"model":"m","input":"hi","temperature":5}`)
	run("responses bad input", ck, "/proxy/"+esc(pid)+"/responses", `{"model":"m","input":7}`)
	run("anthropic unknown provider", c, "/anthropic-proxy/"+missing+"/v1/messages", `{"model":"m","max_tokens":5,"messages":[]}`)
	run("anthropic bad max_tokens", c, anth, `{"model":"m","max_tokens":0,"messages":[]}`)
	run("anthropic bad messages", c, anth, `{"model":"m","max_tokens":5,"messages":[{"role":"bot","content":"x"}]}`)

	// ---- Responses → Chat Completions -----------------------------------
	rich := `{"model":"mock-custom","instructions":"be brief","stream":true,"temperature":0.5,"max_output_tokens":300,` +
		`"metadata":{"k":"v"},"reasoning":{"effort":"low"},"text":{"format":{"type":"json_schema","name":"out","schema":{"type":"object"}}},` +
		`"tool_choice":"auto","tools":[{"type":"function","name":"get_weather","description":"wx","parameters":{"type":"object","properties":{"city":{"type":"string"},"opts":{"type":"object"}}}},{"type":"web_search"}],` +
		`"input":[{"role":"developer","content":"dev note"},{"type":"message","role":"user","content":[{"type":"input_text","text":"weather?"},{"type":"input_image","image_url":"data:image/png;base64,AAAA"}]},` +
		`{"type":"function_call","call_id":"call_prev","name":"get_weather","arguments":"{\"city\":\"Rome\"}"},{"type":"function_call_output","call_id":"call_prev","output":"sunny"},` +
		`{"type":"message","role":"assistant","content":[{"type":"output_text","text":"It is sunny."}]},{"role":"user","content":"and Paris?"}]}`
	run("responses stream reasoning+text", ck, resp, rich, mockllm.Reply{Reasoning: "think first", Text: "Paris is cloudy"})
	run("responses stream tool call", ck, resp, `{"model":"mock-custom","input":"call it","stream":true,"tool_choice":{"type":"function","name":"get_weather"},"tools":[{"type":"function","name":"get_weather","strict":true}]}`,
		mockllm.Reply{Text: "checking", ToolCalls: []mockllm.ToolCall{{Name: "get_weather", Args: `{"city":"Paris"}`}, {Name: "get_time", Args: `{"tz":"CET"}`}}})
	run("responses non-stream", ck, "/proxy/"+esc(pid)+"/responses", `{"input":"no model given","top_p":0.5}`, mockllm.Reply{Text: "plain answer", Usage: &mockllm.Usage{Input: 7, Output: 3}})
	run("responses stream in-stream error", ck, resp, `{"model":"mock-custom","input":"x","stream":true}`, mockllm.Reply{Text: "half way", StreamError: "upstream blew up mid-stream"})
	run("responses stream cut", ck, resp, `{"model":"mock-custom","input":"x","stream":true}`, mockllm.Reply{Text: "half way", Cut: true})
	run("responses stream truncated", ck, resp, `{"model":"mock-custom","input":"x","stream":true}`, mockllm.Reply{Text: "half way", Truncate: true})
	run("responses non-stream truncated", ck, resp, `{"model":"mock-custom","input":"x"}`, mockllm.Reply{Text: "half way", Truncate: true})
	run("responses stream malformed", ck, resp, `{"model":"mock-custom","input":"x","stream":true}`, mockllm.Reply{Text: "half way", Malformed: true})
	run("responses stream upstream 400", ck, resp, `{"model":"mock-custom","input":"x","stream":true}`, mockllm.Reply{Status: 400, ErrorMessage: "bad request upstream"})
	run("responses non-stream upstream 404 text", ck, resp, `{"model":"mock-custom","input":"x"}`, mockllm.Reply{Status: 404, ErrorBody: "no such thing"})
	retry := http.Header{"Retry-After-Ms": {"1"}}
	run("responses stream upstream 500 retried", ck, resp, `{"model":"mock-custom","input":"x","stream":true}`,
		mockllm.Reply{Status: 500, ErrorMessage: "flaky", Header: retry}, mockllm.Reply{Status: 503, ErrorBody: `{"error":{"code":5}}`, Header: retry}, mockllm.Reply{Text: "third time lucky"})
	run("responses stream upstream 429 exhausted", ck, resp, `{"model":"mock-custom","input":"x","stream":true}`,
		mockllm.Reply{Status: 429, ErrorMessage: "slow down", Header: retry}, mockllm.Reply{Status: 429, ErrorMessage: "slow down", Header: retry}, mockllm.Reply{Status: 429, ErrorMessage: "still", Header: retry})

	// ---- Anthropic → Chat Completions ------------------------------------
	richA := `{"model":"mock-custom","max_tokens":999999,"stream":true,"system":[{"type":"text","text":"sys one"},{"type":"text","text":"sys two"}],` +
		`"temperature":0.2,"top_p":0.9,"stop_sequences":["END"],"tool_choice":{"type":"any"},` +
		`"tools":[{"name":"get_weather","description":"wx","input_schema":{"type":"object","properties":{"city":{"type":"string"}}}}],` +
		`"messages":[{"role":"user","content":[{"type":"text","text":"weather?"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"AAAA"}}]},` +
		`{"role":"assistant","content":[{"type":"text","text":"checking"},{"type":"tool_use","id":"toolu_prev","name":"get_weather","input":{"city":"Rome"}}]},` +
		`{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_prev","content":"sunny"}]},{"role":"assistant","content":"{"}]}`
	run("anthropic stream rich", c, anth, richA, mockllm.Reply{Text: `"city":"Paris"}`})
	run("anthropic stream tool calls", c, anth, `{"model":"mock-custom","max_tokens":64,"stream":true,"tool_choice":{"type":"tool","name":"get_weather"},"tools":[{"name":"get_weather","input_schema":{"type":"object"}}],"messages":[{"role":"user","content":"go"}]}`,
		mockllm.Reply{Text: "on it", ToolCalls: []mockllm.ToolCall{{Name: "get_weather", Args: `{"city":"Paris"}`}, {Name: "get_time"}}})
	run("anthropic non-stream", c, anth, `{"model":"mock-custom","max_tokens":64,"messages":[{"role":"user","content":"hi"}]}`,
		mockllm.Reply{Text: "hello", ToolCalls: []mockllm.ToolCall{{Name: "f", Args: `{"a":1}`}}, Usage: &mockllm.Usage{Input: 4, Output: 2}})
	run("anthropic stream reasoning only", c, anth, `{"model":"mock-custom","max_tokens":64,"stream":true,"messages":[{"role":"user","content":"hi"}]}`, mockllm.Reply{Reasoning: "hmm", FinishReason: "length"})
	run("anthropic stream in-stream error", c, anth, `{"model":"mock-custom","max_tokens":64,"stream":true,"messages":[{"role":"user","content":"x"}]}`, mockllm.Reply{Text: "half way", StreamError: "upstream blew up mid-stream"})
	run("anthropic stream cut", c, anth, `{"model":"mock-custom","max_tokens":64,"stream":true,"messages":[{"role":"user","content":"x"}]}`, mockllm.Reply{Text: "half way", Cut: true})
	run("anthropic stream truncated", c, anth, `{"model":"mock-custom","max_tokens":64,"stream":true,"messages":[{"role":"user","content":"x"}]}`, mockllm.Reply{Text: "half way", Truncate: true})
	run("anthropic non-stream truncated", c, anth, `{"model":"mock-custom","max_tokens":64,"messages":[{"role":"user","content":"x"}]}`, mockllm.Reply{Text: "half way", Truncate: true})
	run("anthropic stream malformed", c, anth, `{"model":"mock-custom","max_tokens":64,"stream":true,"messages":[{"role":"user","content":"x"}]}`, mockllm.Reply{Text: "half way", Malformed: true})
	run("anthropic stream upstream 401", c, anth, `{"model":"mock-custom","max_tokens":64,"stream":true,"messages":[{"role":"user","content":"x"}]}`, mockllm.Reply{Status: 401, ErrorMessage: "bad key"})
	run("anthropic non-stream upstream 422", c, anth, `{"model":"mock-custom","max_tokens":64,"messages":[{"role":"user","content":"x"}]}`, mockllm.Reply{Status: 422, ErrorBody: `{"detail":"nope"}`})
	run("anthropic stream upstream 500 retried", c, anth, `{"model":"mock-custom","max_tokens":64,"stream":true,"messages":[{"role":"user","content":"x"}]}`,
		mockllm.Reply{Status: 500, ErrorMessage: "flaky", Header: retry}, mockllm.Reply{Text: "second time"})

	// A model that is "not a chat model" falls back to /responses (in Go
	// too: prepare hands over both requests, and the API type Go learns is
	// recorded in Node's cache), and is then remembered: the next request
	// goes straight to /responses.
	notChat := mockllm.Reply{Status: 400, ErrorMessage: "This model is not a chat model; use v1/responses"}
	llm.Reset()
	llm.On(func(r *mockllm.Request) bool { return r.Kind == mockllm.KindChat && r.Model == "mock-resp-only" }, notChat)
	llm.Enqueue(mockllm.Reply{Text: "via responses"}, mockllm.Reply{Text: "cached route"})
	res := c.post(anth, json.RawMessage(`{"model":"mock-resp-only","max_tokens":64,"stream":true,"messages":[{"role":"user","content":"x"}]}`))
	b36Record(rec, "anthropic not-chat fallback", res, llm.Requests())
	llm.Reset()
	llm.Enqueue(mockllm.Reply{Text: "cached route"})
	res = c.post(anth, json.RawMessage(`{"model":"mock-resp-only","max_tokens":64,"messages":[{"role":"user","content":"x"}]}`))
	b36Record(rec, "anthropic cached responses route", res, llm.Requests())

	// The /responses route, now remembered: its failures are errors too.
	ra := `{"model":"mock-resp-only","max_tokens":64,"stream":true,"messages":[{"role":"user","content":"x"}]}`
	run("via responses stream tool calls", c, anth, ra,
		mockllm.Reply{Text: "on it", ToolCalls: []mockllm.ToolCall{{Name: "get_weather", Args: `{"city":"Paris"}`}}, Usage: &mockllm.Usage{Input: 5, Output: 3}})
	run("via responses stream failed", c, anth, ra, mockllm.Reply{Text: "partial words", StreamError: "upstream fell over"})
	run("via responses stream truncated", c, anth, ra, mockllm.Reply{Text: "partial words", Truncate: true})
	run("via responses stream cut", c, anth, ra, mockllm.Reply{Text: "partial words", Cut: true})
	run("via responses stream malformed", c, anth, ra, mockllm.Reply{Text: "partial words", Malformed: true})
	run("via responses stream upstream 400", c, anth, ra, mockllm.Reply{Status: 400, ErrorMessage: "bad request upstream"})
	run("via responses stream upstream 500 retried", c, anth, ra, mockllm.Reply{Status: 500, ErrorMessage: "flaky"}, mockllm.Reply{Text: "second time"})
	run("via responses non-stream upstream 404", c, anth, `{"model":"mock-resp-only","max_tokens":64,"messages":[{"role":"user","content":"x"}]}`,
		mockllm.Reply{Status: 404, ErrorBody: "no such thing"})
	run("via responses non-stream malformed", c, anth, `{"model":"mock-resp-only","max_tokens":64,"messages":[{"role":"user","content":"x"}]}`,
		mockllm.Reply{Malformed: true})

	goldenCompare(t, "proxy_b36.golden.txt", rec.lines)
}

var (
	b36IDs     = regexp.MustCompile(`\b(resp|msg|rs|fc|call|toolu)_[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`)
	b36Created = regexp.MustCompile(`"created_at":\d+`)
)

// b36Record appends a scenario: the answer, then each upstream request.
func b36Record(rec *b32Rec, label string, res *ctResp, reqs []mockllm.Request) {
	ids := map[string]string{}
	norm := func(s string) string {
		s = b36Created.ReplaceAllString(s, `"created_at":<T>`)
		return b36IDs.ReplaceAllStringFunc(s, func(id string) string {
			if n, ok := ids[id]; ok {
				return n
			}
			prefix := id[:strings.IndexByte(id, '_')]
			n := fmt.Sprintf("%s_<%d>", prefix, len(ids)+1)
			ids[id] = n
			return n
		})
	}
	rec.line("== %s -> %d", label, res.Status)
	h := res.Header.Clone()
	if strings.HasPrefix(h.Get("Content-Type"), "text/event-stream") {
		h.Del("Content-Length")
	}
	if h.Get("Etag") != "" {
		h.Set("Etag", "<etag>") // the body carries random ids
	}
	rec.headers("  ", h)
	if strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		sc := bufio.NewScanner(bytes.NewReader(res.Body))
		sc.Buffer(make([]byte, 1<<20), 16<<20)
		for sc.Scan() {
			if line := sc.Text(); line != "" {
				rec.line("  | %s", norm(line))
			}
		}
		if !bytes.HasSuffix(res.Body, []byte("\n\n")) {
			rec.line("  | <no final blank line>")
		}
	} else {
		rec.line("  %s", norm(string(res.Body)))
	}
	for i, r := range reqs {
		var stainless []string
		for k := range r.Header {
			if lk := strings.ToLower(k); strings.HasPrefix(lk, "x-stainless-retry") || lk == "x-stainless-lang" || lk == "openai-intent" {
				stainless = append(stainless, lk+"="+r.Header.Get(k))
			}
		}
		sort.Strings(stainless)
		rec.line("  upstream[%d] %s %s auth=%q accept=%q ctype=%q %s", i, r.Method, r.Path, r.Header.Get("Authorization"), r.Header.Get("Accept"), r.Header.Get("Content-Type"), strings.Join(stainless, " "))
		rec.line("    %s", norm(string(r.Body)))
	}
}

// b36Open starts a request and returns once its status line arrived (or,
// with wait=false, right after sending it); cancel drops the connection.
func b36Open(t *testing.T, path, body string, hdr http.Header) (cancel func(), resp chan *http.Response) {
	t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ctBase+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range hdr {
		req.Header[k] = v
	}
	out := make(chan *http.Response, 1)
	go func() {
		r, err := (&http.Client{Transport: &http.Transport{DisableKeepAlives: true}}).Do(req)
		if err != nil {
			out <- nil
			return
		}
		out <- r
	}()
	return stop, out
}

// TestCtProxyB36Disconnect: a client that goes away cancels the upstream
// request, whether the upstream is still before its headers (stall), or
// mid-stream (hold), for both proxies, streaming or not. Before B36 Node
// kept reading a held upstream to its end, i.e. forever here.
func TestCtProxyB36Disconnect(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	p, _ := ctProvider(t, c, llm, "custom")
	pid := str(p["id"])
	auth := http.Header{"Authorization": {"Bearer ct-key"}}
	cases := []struct {
		name, path, body string
		reply            mockllm.Reply
		midStream        string // a body fragment to read before hanging up
		viaResponses     string // a model chat/completions calls "not a chat model": the request falls back to /responses
	}{
		{"responses stream held", "/proxy/" + esc(pid) + "/v1/responses", `{"model":"mock-custom","input":"x","stream":true}`, mockllm.Reply{Text: "partial words", Hold: true}, "partial", ""},
		{"responses stream stalled", "/proxy/" + esc(pid) + "/v1/responses", `{"model":"mock-custom","input":"x","stream":true}`, mockllm.Reply{Stall: true}, "", ""},
		{"responses non-stream held", "/proxy/" + esc(pid) + "/responses", `{"model":"mock-custom","input":"x"}`, mockllm.Reply{Text: "partial words", Hold: true}, "", ""},
		{"anthropic stream held", "/anthropic-proxy/" + esc(pid) + "/v1/messages", `{"model":"mock-custom","max_tokens":64,"stream":true,"messages":[{"role":"user","content":"x"}]}`, mockllm.Reply{Text: "partial words", Hold: true}, "partial", ""},
		{"anthropic stream stalled", "/anthropic-proxy/" + esc(pid) + "/v1/messages", `{"model":"mock-custom","max_tokens":64,"stream":true,"messages":[{"role":"user","content":"x"}]}`, mockllm.Reply{Stall: true}, "", ""},
		{"anthropic non-stream stalled", "/anthropic-proxy/" + esc(pid) + "/v1/messages", `{"model":"mock-custom","max_tokens":64,"messages":[{"role":"user","content":"x"}]}`, mockllm.Reply{Stall: true}, "", ""},
		{"anthropic via responses stream held", "/anthropic-proxy/" + esc(pid) + "/v1/messages", `{"model":"mock-dc-resp-1","max_tokens":64,"stream":true,"messages":[{"role":"user","content":"x"}]}`, mockllm.Reply{Text: "partial words", Hold: true}, "partial", "mock-dc-resp-1"},
		{"anthropic via responses non-stream stalled", "/anthropic-proxy/" + esc(pid) + "/v1/messages", `{"model":"mock-dc-resp-2","max_tokens":64,"messages":[{"role":"user","content":"x"}]}`, mockllm.Reply{Stall: true}, "", "mock-dc-resp-2"},
	}
	for _, tc := range cases {
		t.Run(strings.ReplaceAll(tc.name, " ", "_"), func(t *testing.T) {
			llm.Reset()
			kind := mockllm.KindChat
			if tc.viaResponses != "" {
				kind = mockllm.KindResponses
				llm.On(func(r *mockllm.Request) bool { return r.Kind == mockllm.KindChat && r.Model == tc.viaResponses },
					mockllm.Reply{Status: 400, ErrorMessage: "This model is not a chat model; use v1/responses"})
			}
			llm.Enqueue(tc.reply)
			cancel, respc := b36Open(t, tc.path, tc.body, auth)
			defer cancel()
			if _, ok := llm.WaitFor(10*time.Second, func(r *mockllm.Request) bool { return r.Kind == kind }); !ok {
				t.Fatal("the request never reached the upstream")
			}
			if tc.midStream != "" {
				var resp *http.Response
				select {
				case resp = <-respc:
				case <-time.After(10 * time.Second):
					t.Fatal("no response headers")
				}
				if resp == nil {
					t.Fatal("request failed")
				}
				buf := make([]byte, 0, 4096)
				tmp := make([]byte, 1024)
				deadline := time.Now().Add(10 * time.Second)
				for !strings.Contains(string(buf), tc.midStream) {
					if time.Now().After(deadline) {
						t.Fatalf("never saw %q: %s", tc.midStream, buf)
					}
					n, err := resp.Body.Read(tmp)
					buf = append(buf, tmp[:n]...)
					if err == io.EOF {
						t.Fatalf("stream ended before the hang-up: %s", buf)
					}
				}
			} else {
				time.Sleep(200 * time.Millisecond)
			}
			cancel()
			if !llm.WaitAborts(10*time.Second, 1) {
				t.Fatal("the upstream request was not cancelled after the client went away")
			}
		})
	}
}
