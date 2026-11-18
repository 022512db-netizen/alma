//go:build contract

package contract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// TestCtChromeRelayTools: the twelve ChromeRelay* agent tools in a turn. A
// peer plays the extension (fakeExtension for tabs and uploads, b71Page for
// the page). What the model sees, the persisted parts and every request the
// extension got are the golden (recorded in node mode). In go mode Go owns
// the socket and the Go turn runs the tools on its hub (native_chromerelay.go):
// its requests are treq_<n>, Node's (bridged through Go's hub) req_<n>.
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestCtChromeRelayTools sh scripts/contract.sh node
//	CT_RUN=TestCtChromeRelayTools sh scripts/contract.sh go
func TestCtChromeRelayTools(t *testing.T) {
	c := newClient(t)
	crSkipIfRealExtension(t, c)
	pg := &b71Page{ax: b71AX, read: `{"title":"Art","content":"<p>x <b>y</b></p>"}`}
	p := peerDial(t, "/ws/browser-relay?token="+crToken(c), func(p *ctPeer, m map[string]any) {
		switch str(m["method"]) {
		case "tabs.list", "tabs.create", "tabs.navigate", "tabs.screenshot":
			fakeExtension(p, m)
			return
		}
		switch str(dig(m, "params", "method")) {
		case "DOM.querySelector", "DOM.setFileInputFiles":
			fakeExtension(p, m)
			return
		}
		pg.handle(p, m)
	})
	eventually(t, 5*time.Second, "relay connected", func() bool { return crConnected(c) })
	t.Cleanup(func() {
		p.close()
		eventually(t, 5*time.Second, "relay disconnected", func() bool { return !crConnected(c) })
	})

	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	ws := wsDial(t, "/ws/threads")
	upload := filepath.Join(t.TempDir(), "ct-upload.txt")
	if err := os.WriteFile(upload, []byte("ct"), 0o644); err != nil {
		t.Fatal(err)
	}
	uj, _ := json.Marshal(upload)

	calls := []mockllm.ToolCall{
		{ID: "call_cr_list", Name: "ChromeRelayListTabs", Args: `{}`},
		{ID: "call_cr_create", Name: "ChromeRelayNavigate", Args: `{"url":"https://ct.example/new"}`},
		{ID: "call_cr_nav", Name: "ChromeRelayNavigate", Args: `{"tabId":1,"url":"https://ct.example/two"}`},
		{ID: "call_cr_nav_err", Name: "ChromeRelayNavigate", Args: `{"tabId":13,"url":"https://ct.example/bad"}`},
		{ID: "call_cr_click", Name: "ChromeRelayClick", Args: `{"tabId":1,"selector":"#q"}`},
		{ID: "call_cr_type", Name: "ChromeRelayType", Args: `{"tabId":1,"selector":"#q","text":"hi","pressEnter":true}`},
		{ID: "call_cr_shot", Name: "ChromeRelayScreenshot", Args: `{"tabId":1}`},
		{ID: "call_cr_shot_fail", Name: "ChromeRelayScreenshot", Args: `{"tabId":99}`},
		{ID: "call_cr_read", Name: "ChromeRelayRead", Args: `{"tabId":1}`},
		{ID: "call_cr_readdom", Name: "ChromeRelayReadDom", Args: `{"tabId":1}`},
		{ID: "call_cr_eval", Name: "ChromeRelayEval", Args: `{"tabId":1,"code":"document.title"}`},
		{ID: "call_cr_eval_err", Name: "ChromeRelayEval", Args: `{"tabId":13,"code":"1"}`},
		{ID: "call_cr_scroll", Name: "ChromeRelayScroll", Args: `{"tabId":1,"direction":"up","amount":300}`},
		{ID: "call_cr_upload", Name: "ChromeRelayUpload", Args: `{"tabId":1,"selector":"#f","filePath":` + string(uj) + `}`},
		{ID: "call_cr_back", Name: "ChromeRelayBack", Args: `{"tabId":1}`},
		{ID: "call_cr_forward", Name: "ChromeRelayForward", Args: `{"tabId":1}`},
	}
	// First calls load the deferred tools; then one call a step, so the
	// extension's requests come in a fixed order.
	var load []mockllm.ToolCall
	for _, n := range []string{"ChromeRelayListTabs", "ChromeRelayNavigate", "ChromeRelayClick", "ChromeRelayType", "ChromeRelayScreenshot",
		"ChromeRelayRead", "ChromeRelayReadDom", "ChromeRelayEval", "ChromeRelayScroll", "ChromeRelayUpload", "ChromeRelayBack", "ChromeRelayForward"} {
		load = append(load, mockllm.ToolCall{ID: "call_cr_load_" + n, Name: n, Args: `{}`})
	}
	const tag = "ct-chrome-relay-tools"
	// After a screenshot the last user message is the image's, so the tag is
	// looked for in the whole request.
	mine := func(r *mockllm.Request) bool { return r.Stream && strings.Contains(string(r.Body), tag) }
	prev := load[len(load)-1].ID
	for _, call := range calls {
		after, cur := prev, call
		llm.Once(func(r *mockllm.Request) bool {
			return mine(r) && r.HasToolResult(after) && !r.HasToolResult(cur.ID)
		}, mockllm.Reply{ToolCalls: []mockllm.ToolCall{cur}})
		prev = call.ID
	}
	last := prev
	llm.On(func(r *mockllm.Request) bool { return mine(r) && r.HasToolResult(last) }, mockllm.Reply{Text: tag + " done"})
	llm.Once(func(r *mockllm.Request) bool { return mine(r) && !r.HasToolResult(load[0].ID) }, mockllm.Reply{ToolCalls: load})
	turnEvents(t, ws, generate(t, ws, tid, model, tag+" go"), tid)

	shotPath := regexp.MustCompile(`[^"\s]*alma-chrome-screenshot-full-\d+\.jpg`)
	norm := func(s string) string {
		s = strings.ReplaceAll(s, string(uj[1:len(uj)-1]), "<upload>")
		s = shotPath.ReplaceAllString(s, "<tmp>/alma-chrome-screenshot-full-<ms>.jpg")
		s = b71Trim.ReplaceAllString(s, `"<VAR>.trim is not a function"`)
		return b71Age.ReplaceAllString(s, "captured <N>s ago")
	}
	var lines []string

	// What the model saw: the tool message, and the user message an image goes in.
	results := map[string]string{}
	for _, r := range llm.RequestsOf(mockllm.KindChat) {
		if !r.Stream {
			continue
		}
		var body struct {
			Messages []map[string]any `json:"messages"`
		}
		if err := json.Unmarshal(r.Body, &body); err != nil {
			t.Fatal(err)
		}
		for i, m := range body.Messages {
			id, _ := m["tool_call_id"].(string)
			if !strings.HasPrefix(id, "call_cr_") || strings.HasPrefix(id, "call_cr_load_") {
				continue
			}
			end := i + 1
			if end < len(body.Messages) && body.Messages[end]["role"] == "user" {
				end++
			}
			b, _ := json.Marshal(body.Messages[i:end])
			results[id] = string(b)
		}
	}
	parts := map[string]string{}
	for _, m := range c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr() {
		ps, _ := dig(m, "message", "parts").([]any)
		for _, p := range ps {
			if id := str(dig(p, "toolCallId")); strings.HasPrefix(id, "call_cr_") && !strings.HasPrefix(id, "call_cr_load_") {
				b, _ := json.Marshal(map[string]any{"state": dig(p, "state"), "errorText": dig(p, "errorText"), "output": dig(p, "output")})
				parts[id] = string(b)
			}
		}
	}
	for _, call := range calls {
		if results[call.ID] == "" || parts[call.ID] == "" {
			t.Errorf("%s: no result", call.ID)
		}
		lines = append(lines, call.ID+" model: "+norm(results[call.ID]), call.ID+" part: "+norm(parts[call.ID]))
	}

	// What the extension was asked; the settle loop's identical polls are one line.
	want := "req_"
	if ctServer() == "go" {
		want = "treq_"
	}
	last = ""
	for _, m := range p.received(func(m map[string]any) bool { _, ok := m["id"]; return ok }) {
		id := str(m["id"])
		if !strings.HasPrefix(id, want) {
			t.Errorf("request %s %s: not %s<n>", id, str(m["method"]), want)
		}
		l := "> " + str(m["method"]) + " " + norm(b71Params(m["params"]))
		if l != last {
			lines = append(lines, l)
		}
		last = l
	}
	goldenCompare(t, "chrome-relay-tools.golden.txt", lines)
}
