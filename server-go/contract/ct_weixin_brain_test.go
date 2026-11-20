//go:build contract

package contract

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// The WeChat bot's brain (WeixinBridge): the conversation → thread mapping
// and its title, a turn started over /ws/threads and its reply, a long
// reply, the early send at a turn's first tool call (and the final reply
// without what it already sent), the commands (/help, /new, /threads,
// /thread, /model, /stop), a message that starts with a path (a turn, not a
// command) and a turn whose stream fails. The WeixinBot polls a fake ilink
// API served here (getupdates hands out the test's messages; sendmessage
// is recorded), named by the credentials.json the test writes, against a
// mock LLM. The transcript — the bot's sends, in order — is compared with
// testdata/weixin-brain.golden.txt, recorded from Node. In go mode the
// brain runs in Go (internal/weixinbridge) and Node's WeixinBot keeps the
// transport; ALMA_NODE_WEIXIN=1 keeps the whole bot in Node. Nothing here
// reaches ilinkai.weixin.qq.com.
func TestCtWeixinBrain(t *testing.T) {
	c := newClient(t)
	ctSandboxHome(t, c)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	// Threads that were here before (the Discord and Telegram brains make
	// a "Second chat" of their own) are not this test's.
	before := map[string]bool{}
	for _, th := range c.get("/api/threads?showExternal=true").Want(200).Arr() {
		if o, ok := th.(map[string]any); ok {
			before[fmt.Sprint(o["id"])] = true
		}
	}

	const user = "wxid_ct_owner@im.wechat"
	var (
		mu    sync.Mutex
		queue []map[string]any
		sent  []string
		seq   int
	)
	ilink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/ilink/bot/getupdates":
			// Held like the real long poll, but short: messages go out at once.
			deadline := time.Now().Add(1100 * time.Millisecond)
			for {
				mu.Lock()
				if len(queue) > 0 || time.Now().After(deadline) {
					msgs := queue
					queue = nil
					seq++
					n := seq
					mu.Unlock()
					if msgs == nil {
						msgs = []map[string]any{}
					}
					json.NewEncoder(w).Encode(map[string]any{"ret": 0, "msgs": msgs, "get_updates_buf": fmt.Sprintf("ct-%d", n)})
					return
				}
				mu.Unlock()
				select {
				case <-r.Context().Done():
					return
				case <-time.After(50 * time.Millisecond):
				}
			}
		case "/ilink/bot/sendmessage":
			var d struct {
				Msg struct {
					ToUserID     string `json:"to_user_id"`
					ContextToken string `json:"context_token"`
					ItemList     []struct {
						Type     int `json:"type"`
						TextItem struct {
							Text string `json:"text"`
						} `json:"text_item"`
					} `json:"item_list"`
				} `json:"msg"`
			}
			json.Unmarshal(body, &d)
			line := fmt.Sprintf("to=%q ctx=%q", d.Msg.ToUserID, d.Msg.ContextToken)
			for _, it := range d.Msg.ItemList {
				line += fmt.Sprintf(" type=%d %q", it.Type, it.TextItem.Text)
			}
			mu.Lock()
			sent = append(sent, line)
			mu.Unlock()
			io.WriteString(w, `{"ret":0}`)
		case "/ilink/bot/getconfig":
			io.WriteString(w, `{"ret":0,"typing_ticket":"ct-ticket"}`)
		default:
			io.WriteString(w, `{"ret":0}`)
		}
	}))
	t.Cleanup(ilink.Close)

	wxDir := filepath.Join(os.Getenv("ALMA_CT_DATA"), "weixin-state")
	creds := filepath.Join(wxDir, "credentials.json")
	cursor := filepath.Join(wxDir, "cursor.json")
	os.Remove(cursor)
	if err := os.MkdirAll(wxDir, 0o755); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]any{"bot_token": "ct-bot-token", "base_url": ilink.URL, "bot_id": "ct@im.bot", "user_id": "ct@im.wechat"})
	if err := os.WriteFile(creds, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(creds); os.Remove(cursor) })

	var paras []string
	for i := 1; i <= 6; i++ {
		paras = append(paras, fmt.Sprintf("Paragraph %d of the long reply. ", i)+strings.Repeat(fmt.Sprintf("Sentence %d keeps the paragraph going. ", i), 6))
	}
	long := strings.Join(paras, "\n\n")
	const callID = "call_ctwx_tool"
	// A thread's later turns carry the tool result in their history: only
	// the tool turn's own follow-up takes this answer.
	llm.On(func(r *mockllm.Request) bool {
		return r.Stream && r.HasToolResult(callID) && strings.Contains(r.LastUserText(), "ctwx-tool")
	}, mockllm.Reply{Text: "Checked: ctwx-tool-ok came back."})
	llm.On(mockllm.MatchUserText("ctwx-tool"), mockllm.Reply{Text: "Let me check that first.", ToolCalls: []mockllm.ToolCall{{ID: callID, Name: "Bash", Args: `{"command":"echo ctwx-tool-ok","description":"contract test"}`}}})
	llm.On(mockllm.MatchUserText("ctwx-fail"), mockllm.Reply{Text: "half way", StreamError: "upstream blew up mid-stream"})
	llm.On(mockllm.MatchUserText("ctwx-path"), mockllm.Reply{Text: "That path is not a command."})
	llm.On(mockllm.MatchUserText("ctwx-long"), mockllm.Reply{Text: long})
	llm.On(mockllm.MatchUserText("ctwx-short"), mockllm.Reply{Text: "Short answer from the mock."})

	sentCount := func() int {
		mu.Lock()
		defer mu.Unlock()
		return len(sent)
	}
	parentRe := regexp.MustCompile(`继承自 [^…]{8}…`)
	listRe := regexp.MustCompile(`(?m)^\d+\. (.*?)(?: ✅)?$`)
	var lines []string
	var lastTexts []string
	msgN := 0
	step := func(label, text string, want int) {
		t.Helper()
		before := sentCount()
		msgN++
		mu.Lock()
		queue = append(queue, map[string]any{
			"message_type": 1, "message_id": 9000 + msgN, "from_user_id": user, "to_user_id": "ct@im.bot",
			"context_token": fmt.Sprintf("ctx-%d", msgN),
			"item_list":     []any{map[string]any{"type": 1, "text_item": map[string]any{"text": text}}},
		})
		mu.Unlock()
		deadline := time.Now().Add(60 * time.Second)
		for sentCount() < before+want {
			if time.Now().After(deadline) {
				mu.Lock()
				so := strings.Join(sent[before:], "\n")
				mu.Unlock()
				t.Fatalf("%s: %d of %d sends\nso far:\n%s\nthis step:\n%s", label, sentCount()-before, want, strings.Join(lines, "\n"), so)
			}
			time.Sleep(50 * time.Millisecond)
		}
		// Past any late send.
		time.Sleep(2500 * time.Millisecond)
		mu.Lock()
		got := append([]string(nil), sent[before:]...)
		mu.Unlock()
		if len(got) != want {
			t.Errorf("%s: %d sends, want %d", label, len(got), want)
		}
		lastTexts = nil
		for _, s := range got {
			if i := strings.Index(s, " type=1 "); i >= 0 {
				var txt string
				json.Unmarshal([]byte(s[i+len(" type=1 "):]), &txt)
				lastTexts = append(lastTexts, txt)
			}
			s = strings.ReplaceAll(s, model, "MODEL")
			s = parentRe.ReplaceAllString(s, "继承自 ID…")
			switch label {
			case "threads":
				s = threadsLine(s)
			case "thread":
				s = label + " (checked below)"
			}
			if len(s) > 400 {
				s = fmt.Sprintf("%s... (%d bytes)", s[:400], len(s))
			}
			lines = append(lines, label+" > "+s)
		}
	}

	ctPatchSettingsUndo(t, c, map[string]any{"weixin": map[string]any{"enabled": true, "defaultModel": model}})
	// The poll is running once getupdates is asked twice.
	deadline := time.Now().Add(30 * time.Second)
	for {
		mu.Lock()
		n := seq
		mu.Unlock()
		if n >= 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the WeixinBot never polled the fake ilink API")
		}
		time.Sleep(100 * time.Millisecond)
	}
	time.Sleep(1500 * time.Millisecond)

	step("short", "hello ctwx-short", 1)
	// A message written into the bound thread outside a WeChat turn (a
	// routine's result, `alma thread notify`) goes to the chat too, once.
	var bound string
	for _, th := range c.get("/api/threads?showExternal=true").Want(200).Arr() {
		if o, ok := th.(map[string]any); ok && !before[fmt.Sprint(o["id"])] && fmt.Sprint(o["title"]) == "WeChat: hello ctwx-short" {
			bound = fmt.Sprint(o["id"])
		}
	}
	if bound == "" {
		t.Fatal("no thread bound to the WeChat chat")
	}
	{
		before := sentCount()
		c.post("/api/threads/"+bound+"/notify", map[string]any{"text": "Routine result: ctwx-notify done."}).Want(200)
		deadline := time.Now().Add(30 * time.Second)
		for sentCount() < before+1 && time.Now().Before(deadline) {
			time.Sleep(50 * time.Millisecond)
		}
		time.Sleep(2500 * time.Millisecond)
		mu.Lock()
		got := append([]string(nil), sent[before:]...)
		mu.Unlock()
		for _, s := range got {
			lines = append(lines, "notify > "+s)
		}
		if len(got) != 1 {
			t.Errorf("notify: %d sends, want 1", len(got))
		}
	}
	step("long", "tell me ctwx-long", 1)
	squash := regexp.MustCompile(`\s+`)
	lines = append(lines, fmt.Sprintf("long full %v", strings.TrimSpace(squash.ReplaceAllString(strings.Join(lastTexts, " "), " ")) == strings.TrimSpace(squash.ReplaceAllString(long, " "))))
	step("tool", "please ctwx-tool", 2)
	step("help", "/help", 1)
	step("path", "/tmp/ctwx-path.txt 是什么", 1)
	step("stop-idle", "/stop", 1)
	step("new", "/new Second chat", 1)
	// /new's deactivate-all and insert can share a millisecond, so the two
	// mappings' updated_at order is a tie in Node and Go alike: the list is
	// checked as a set, and /thread 2 against the list's second entry.
	step("threads", "/threads", 1)
	listed := listRe.FindAllStringSubmatch(strings.Join(lastTexts, "\n"), -1)
	step("thread", "/thread 2", 1)
	lines = append(lines, fmt.Sprintf("thread 2 is the second listed: %v", len(listed) == 2 && len(lastTexts) == 1 && lastTexts[0] == "✅ 已切换到: \""+listed[1][1]+"\""))
	step("thread-bad", "/thread 9", 1)
	step("model", "/model", 1)
	step("model-pick", "/model 1", 1)
	step("fail", "this one ctwx-fail", 1)

	var titles []string
	for _, th := range c.get("/api/threads?showExternal=true").Want(200).Arr() {
		if o, ok := th.(map[string]any); ok {
			title := fmt.Sprint(o["title"])
			if before[fmt.Sprint(o["id"])] {
				continue
			}
			if strings.Contains(title, "WeChat") || title == "Second chat" {
				titles = append(titles, title)
			}
		}
	}
	sort.Strings(titles)
	lines = append(lines, fmt.Sprintf("titles %q", titles))
	// Distinct prompts that reached the model: retries of the failing
	// stream are not counted.
	prompts := map[string]bool{}
	for _, r := range llm.Requests() {
		if r.IsGeneration() && strings.Contains(r.LastUserText(), "ctwx-") {
			prompts[r.LastUserText()] = true
		}
	}
	lines = append(lines, fmt.Sprintf("prompts %d", len(prompts)))

	// Off before the next test: the bot must not outlive it.
	c.put("/api/settings", map[string]any{"weixin": map[string]any{"enabled": false}}).Want(200)
	time.Sleep(1500 * time.Millisecond)

	got := strings.Join(lines, "\n") + "\n"
	golden := filepath.Join("testdata", "weixin-brain.golden.txt")
	if os.Getenv("CT_UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("golden:\n%s", got)
		return
	}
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

// threadsLine sorts the numbered entries of a /threads reply (their order
// is a tie, see above) and drops the numbers.
func threadsLine(s string) string {
	re := regexp.MustCompile(`\\n\d+\. ([^\\]*)`)
	var items []string
	for _, m := range re.FindAllStringSubmatch(s, -1) {
		items = append(items, m[1])
	}
	sort.Strings(items)
	return re.ReplaceAllString(s, "") + fmt.Sprintf(" entries %q", items)
}
