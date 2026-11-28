//go:build e2e

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// msgAskInput is the AskUserQuestion the scripted model asks
// ($S/msgref/live-ref.mjs's ASK).
var msgAskInput = map[string]any{"questions": []any{
	map[string]any{"question": "Which framework should the new dashboard use?", "header": "Framework", "options": []any{
		map[string]any{"label": "React", "description": "Matches the rest of the app"}, map[string]any{"label": "Svelte"}, map[string]any{"label": "Vue"},
	}},
	map[string]any{"question": "Which features do you need first?", "header": "Features", "multiSelect": true, "options": []any{
		map[string]any{"label": "Charts"}, map[string]any{"label": "Filters"}, map[string]any{"label": "Export"},
	}},
}}

// msgScriptedLLM is an OpenAI-compatible model that calls Bash for "Clean
// the build", AskUserQuestion for "Plan the dashboard", and answers the
// tool results, as the Electron reference's model does.
func msgScriptedLLM(t *testing.T) string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"object":"list","data":[{"id":"fake-1","object":"model"}]}`)
	})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Stream   bool `json:"stream"`
			Messages []struct {
				Role      string          `json:"role"`
				Content   json.RawMessage `json:"content"`
				ToolCalls json.RawMessage `json:"tool_calls"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if !req.Stream {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"id":"x","object":"chat.completion","created":1,"model":"fake-1","choices":[{"index":0,"message":{"role":"assistant","content":"Say hi"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
			return
		}
		text := func(raw json.RawMessage) string {
			var s string
			if json.Unmarshal(raw, &s) == nil {
				return s
			}
			return string(raw)
		}
		reply, tool := "Hello from **native** Alma.", ""
		var args any
		ms := req.Messages
		lastUser := -1
		for i, m := range ms {
			if m.Role == "user" {
				lastUser = i
			}
		}
		after := false
		for _, m := range ms[lastUser+1:] {
			after = after || m.Role == "tool" || (m.Role == "assistant" && len(m.ToolCalls) > 2)
		}
		switch {
		case len(ms) > 0 && ms[len(ms)-1].Role == "user" && strings.Contains(text(ms[len(ms)-1].Content), "<tool_response>"):
			reply = "All set. The build output is clean now."
			if strings.Contains(text(ms[len(ms)-1].Content), "AskUserQuestion") {
				reply = "Great, React with charts and export it is."
			}
		case after:
			reply = "All set. The build output is clean now."
		case lastUser >= 0 && strings.Contains(text(ms[lastUser].Content), "Clean the build"):
			tool, args = "Bash", map[string]any{"command": "kill -0 $$", "description": "Clean the build output"}
		case lastUser >= 0 && strings.Contains(text(ms[lastUser].Content), "Plan the dashboard"):
			tool, args = "AskUserQuestion", msgAskInput
		case lastUser >= 0 && strings.Contains(text(ms[lastUser].Content), "Anything new?"):
			// The no-output sentinel, a character at a time (e2e_n4_silent_test.go).
			reply = "（无输出）"
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fl := w.(http.Flusher)
		send := func(delta any, finish string) {
			fin := any(nil)
			if finish != "" {
				fin = finish
			}
			b, _ := json.Marshal(map[string]any{"id": "x", "object": "chat.completion.chunk", "created": 1, "model": "fake-1",
				"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": fin}}})
			fmt.Fprintf(w, "data: %s\n\n", b)
			fl.Flush()
		}
		if tool != "" {
			a, _ := json.Marshal(args)
			send(map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"index": 0, "id": "call_" + strings.ToLower(tool), "type": "function",
				"function": map[string]any{"name": tool, "arguments": ""}}}}, "")
			send(map[string]any{"tool_calls": []any{map[string]any{"index": 0, "function": map[string]any{"arguments": string(a)}}}}, "")
			send(map[string]any{}, "tool_calls")
		} else {
			words := strings.SplitAfter(reply, " ")
			if reply == "（无输出）" {
				words = strings.Split(reply, "")
			}
			for _, wd := range words {
				send(map[string]any{"content": wd}, "")
				time.Sleep(15 * time.Millisecond)
			}
			send(map[string]any{}, "stop")
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
		fl.Flush()
	})
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return "http://" + ln.Addr().String() + "/v1"
}

const msgGapSeed = `{"threads": [{"id": "msg-d", "title": "Gaps", "model": "fake:fake-1", "metadata": {"activePath": ["msg-d1", "msg-d2", "msg-d3", "msg-d4"]}, "createdAt": "2026-10-30T10:00:00.000Z", "updatedAt": "2026-10-30T10:00:20.000Z", "messages": [
 {"id": "msg-d1", "role": "user", "parts": [{"type": "text", "text": "First question"}], "_parentId": null, "_depth": 0, "_metadata": {}, "_createdAt": "2026-10-30T10:00:00.000Z"},
 {"id": "msg-d2", "role": "assistant", "parts": [{"type": "step-start"}, {"type": "text", "text": "First answer, a single short paragraph.", "state": "done"}], "_parentId": "msg-d1", "_depth": 1, "_metadata": {"model": "fake:fake-1"}, "_createdAt": "2026-10-30T10:00:02.000Z"},
 {"id": "msg-d3", "role": "user", "parts": [{"type": "text", "text": "Second question"}], "_parentId": "msg-d2", "_depth": 2, "_metadata": {}, "_createdAt": "2026-10-30T10:00:04.000Z"},
 {"id": "msg-d4", "role": "assistant", "parts": [{"type": "text", "text": "Second answer, also short.", "state": "done"}], "_parentId": "msg-d3", "_depth": 3, "_metadata": {"model": "fake:fake-1"}, "_createdAt": "2026-10-30T10:00:06.000Z"}]}]}`

// msgE2EStart registers the scripted model, imports seed, and connects a
// native app to ALMA_E2E_URL. has reports whether a thread holds an
// assistant message containing s.
func msgE2EStart(t *testing.T, seed string) (*App, *pump, *ui.Tester, func(id, s string) bool) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	llm := msgScriptedLLM(t)
	ctx := context.Background()
	body, _ := json.Marshal(map[string]any{
		"id": "fake", "name": "Fake", "type": "custom", "apiKey": "x", "baseURL": llm,
		"enabled": true, "models": []string{"fake-1"}, "apiFormat": "openai-chat",
	})
	resp, err := http.Post(base+"/api/providers", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		// Another e2e test of this run made it, with its own LLM: point
		// it at this one.
		req, _ := http.NewRequest(http.MethodPut, base+"/api/providers/fake", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if resp, err = http.DefaultClient.Do(req); err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode >= 300 {
			t.Fatalf("update provider: %d", resp.StatusCode)
		}
	}
	c := api.NewClient(base)
	if err := c.UpdateSettings(ctx, map[string]any{
		"chat":       map[string]any{"defaultModel": "fake:fake-1"},
		"onboarding": map[string]any{"dismissed": true, "permissionsDismissed": true},
		"security":   map[string]any{"autoApproveToolRequests": false},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ImportData(ctx, map[string]any{"version": 1, "data": json.RawMessage(seed)}); err != nil {
		t.Fatal(err)
	}

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	a.Connect(base)
	p.until(t, "connect", 20*time.Second, tt, func() bool {
		return a.connected && a.threadsReady && len(a.models) > 0 && a.defaultModel != ""
	})
	has := func(id, s string) bool {
		ts := a.states[id]
		if ts == nil || ts.data == nil {
			return false
		}
		for i := range ts.data.Messages {
			if m := &ts.data.Messages[i]; m.Role() == "assistant" && strings.Contains(messageText(m), s) {
				return true
			}
		}
		return false
	}
	return a, p, tt, has
}

// TestE2EMsgPending drives the approval card and the AskUserQuestion card
// through the states $S/msgref/live-ref.mjs shoots in Electron. The server
// must run with ALMA_TOOL_APPROVAL=ask (msgref/tab-e2e-ask.sh).
func TestE2EMsgPending(t *testing.T) {
	a, p, tt, has := msgE2EStart(t, msgGapSeed)
	defer a.Close()

	for _, scheme := range []string{"light", "dark"} {
		a.themeSetting = scheme
		tt.SetDark(scheme == "dark")
		sh := func(name string) {
			if only := os.Getenv("MSG_ONLY"); only != "" && !strings.Contains(name, only) {
				return
			}
			shot(t, tt, scheme+"-"+name)
		}
		rest := func() {
			tt.Move(640, 20)
			tt.Advance(700 * time.Millisecond)
		}
		hover := func(s string) {
			if r, ok := tt.Find(s); ok {
				tt.Move(r.X+r.W/2, r.Y+r.H/2)
				tt.Advance(400 * time.Millisecond)
			} else {
				t.Logf("%s: no %q", scheme, s)
			}
		}
		click := func(s string) {
			if err := tt.Click(s); err != nil {
				t.Logf("%s: %v", scheme, err)
			}
			tt.Advance(50 * time.Millisecond)
		}
		say := func(text string) string {
			a.msgUI = msgUIState{}
			a.newChat()
			tt.Advance(100 * time.Millisecond)
			a.send(text)
			p.until(t, "thread for "+text, 10*time.Second, tt, func() bool { return a.current != "" })
			return a.current
		}

		a.msgUI = msgUIState{}
		a.openThread("msg-d")
		p.until(t, "msg-d", 10*time.Second, tt, func() bool {
			ts := a.states["msg-d"]
			return ts != nil && ts.data != nil && len(ts.data.Messages) == 4
		})
		rest()
		sh("d-rest")

		id := say("Clean the build output")
		p.until(t, "approval", 20*time.Second, tt, func() bool { return a.msgPend != nil && len(a.msgPend.approvals) > 0 })
		rest()
		sh("appr-pending")
		hover("Allow")
		sh("appr-hover")
		click("Deny With Reason")
		rest()
		sh("appr-reason")
		click("Enter denial reason...")
		tt.Type("Not now")
		rest()
		sh("appr-reason-typed")
		click("Allow")
		p.until(t, "approved reply", 20*time.Second, tt, func() bool { return has(id, "All set.") && !a.generating[id] })
		tt.Advance(1500 * time.Millisecond)
		rest()
		sh("appr-done")

		id = say("Plan the dashboard")
		p.until(t, "question", 20*time.Second, tt, func() bool { return a.msgPend != nil && len(a.msgPend.questions) > 0 })
		tt.Advance(500 * time.Millisecond)
		rest()
		sh("ask-card")
		tt.Move(n3aWidest(tt, "React")) // the option, not the React button (e2e_n3a_test.go)
		tt.Advance(400 * time.Millisecond)
		sh("ask-hover")
		tt.ClickAt(n3aWidest(tt, "React"))
		tt.Advance(50 * time.Millisecond)
		rest()
		sh("ask-picked")
		click("Next")
		rest()
		sh("ask-q2")
		click("Charts")
		click("Export")
		rest()
		sh("ask-q2-picked")
		click("Submit")
		p.until(t, "answered reply", 20*time.Second, tt, func() bool { return has(id, "Great, React") && !a.generating[id] })
		tt.Advance(1500 * time.Millisecond)
		rest()
		sh("ask-done")
	}
}
