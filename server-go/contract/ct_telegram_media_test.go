//go:build contract

package contract

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// Slice 5 of "Telegram handleUpdate in Go" (server-go/PLAN.md): the
// private chat logs, then media download and hand-off.

// tgOKJSON answers a Bot API call with {ok:true, result}.
func tgOKJSON(result any) func(http.ResponseWriter, *http.Request, string) {
	return func(w http.ResponseWriter, _ *http.Request, _ string) {
		ctAuthWrite(w, 200, map[string]any{"ok": true, "result": result})
	}
}

// sends delivers batch and records the requests whose path ends in one of
// suffixes, once want of them came and nothing more for a moment.
func (h *tgUpdates) sends(label string, want int, quietFor time.Duration, suffixes []string, batch ...any) {
	h.t.Helper()
	h.batches <- batch
	var got []string
	deadline := time.Now().Add(30 * time.Second)
	quiet := time.Now()
	for {
		for _, q := range h.m.take() {
			for _, s := range suffixes {
				if strings.HasSuffix(q.Path, s) {
					got = append(got, h.norm(q.String()))
					quiet = time.Now()
					break
				}
			}
		}
		if len(got) >= want && time.Since(quiet) > quietFor {
			break
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("%s: %d of %d requests: %v", label, len(got), want, got)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(got) != want {
		h.t.Errorf("%s: %d requests, want %d", label, len(got), want)
	}
	for _, g := range got {
		h.record(label + " > " + g)
	}
	if len(got) == 0 {
		h.record(label + " > (nothing)")
	}
}

var tgClockRe = regexp.MustCompile(`^\[\d\d:\d\d:\d\d\]`)

// logFiles records each <dir>/<prefix>_<date>.log line, clocks and dates masked.
func (h *tgUpdates) logFiles(label, dir, prefix string, mask func(string) string) {
	h.t.Helper()
	names, _ := filepath.Glob(filepath.Join(dir, prefix+"_*.log"))
	sort.Strings(names)
	if len(names) == 0 {
		h.record(label + " (no file)")
	}
	for _, n := range names {
		data, err := os.ReadFile(n)
		if err != nil {
			h.t.Fatal(err)
		}
		base := regexp.MustCompile(`_\d{4}-\d\d-\d\d\.log$`).ReplaceAllString(filepath.Base(n), "_<date>.log")
		for _, l := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
			l = tgClockRe.ReplaceAllString(l, "[hh:mm:ss]")
			if mask != nil {
				l = mask(l)
			}
			h.record(label + " " + base + " " + l)
		}
	}
}

// Slice 5a, the private chat logs: a private text and the bot's reply are
// appended to chats/<chat>_<date>.log (in Go mode by Go, the file's only
// writer); a group message and its reply go to the group's log, not there.
func TestCtTelegramUpdatesChatLog(t *testing.T) {
	const (
		private = 9301
		group   = -100931
		member  = 9302
	)
	pre := newClient(t)
	home := ctSandboxHome(t, pre)
	cfg := filepath.Join(home, ".config", "alma")
	chats := filepath.Join(cfg, "chats")
	groups := filepath.Join(cfg, "groups")
	time.Sleep(2500 * time.Millisecond)
	clean := func() {
		for _, g := range []string{filepath.Join(chats, fmt.Sprintf("%d_*.log", private)), filepath.Join(chats, fmt.Sprintf("%d_*.log", group)), filepath.Join(groups, fmt.Sprintf("%d_*.log", group))} {
			names, _ := filepath.Glob(g)
			for _, n := range names {
				_ = os.Remove(n)
			}
		}
	}
	clean()
	t.Cleanup(clean)

	llm := ctLLM(t)
	has := func(s string) func(*mockllm.Request) bool {
		return func(r *mockllm.Request) bool { return strings.Contains(string(r.Body), s) }
	}
	llm.On(has(`Answer ONLY \"YES\" or \"NO\"`), mockllm.Reply{Text: "NO"})
	llm.On(has(`Reply with ONLY \"YES\" or \"NO\"`), mockllm.Reply{Text: "NO"})
	llm.On(has("single emoji reaction"), mockllm.Reply{Text: "none"})
	llm.On(has("SINGLE emoji"), mockllm.Reply{Text: "none"})
	llm.On(has("chat conversation sentiment"), mockllm.Reply{Text: "neutral | 5 | ok"})
	llm.On(tfStream("ct-chatlog-dm"), mockllm.Reply{Text: "ct-chatlog dm reply\nline two"})
	llm.On(tfStream("ct-chatlog-group"), mockllm.Reply{Text: "ct-chatlog group reply"})

	_, model := ctProvider(t, pre, llm, "custom")
	h := newTGUpdates(t, "658:ct-upd-chatlog", 995, []any{fmt.Sprint(private)}, map[string]any{"defaultModel": model})
	h.m.on("POST", h.api+"/getUserProfilePhotos", tgOKJSON(map[string]any{"total_count": 0, "photos": []any{}}))
	h.m.on("POST", h.api+"/getChatMember", tgOKJSON(map[string]any{"status": "member", "user": map[string]any{"id": member, "is_bot": false, "first_name": "Member"}}))
	h.m.on("POST", h.api+"/getChat", tgOKJSON(map[string]any{"id": group, "type": "group", "title": "CT ChatLog"}))

	h.sends("dm", 1, 3*time.Second, []string{"/sendMessage"}, h.update("message", map[string]any{
		"message_id": 31, "date": 1, "text": "ct-chatlog-dm hello\nsecond line",
		"chat": map[string]any{"id": private, "type": "private"},
		"from": map[string]any{"id": private, "is_bot": false, "first_name": "Dee", "username": "ct_dee"},
	}))
	h.sends("group", 1, 3*time.Second, []string{"/sendMessage"}, h.update("message", map[string]any{
		"message_id": 32, "date": 1, "text": "alma ct-chatlog-group what now",
		"chat": map[string]any{"id": group, "type": "group", "title": "CT ChatLog"},
		"from": map[string]any{"id": member, "is_bot": false, "first_name": "Member", "username": "ct_member"},
	}))
	time.Sleep(time.Second)
	h.logFiles("chats", chats, fmt.Sprint(private), nil)
	h.logFiles("chats", chats, fmt.Sprint(group), nil)
	h.logFiles("groups", groups, fmt.Sprint(group), nil)
	h.golden("telegram-updates-chatlog.golden.txt")

	n := tgLogCount(t, regexp.MustCompile(fmt.Sprintf(`\[TelegramBrain\] chat log written in Go: %d_`, private)))
	want := 0
	if tgSliceInGo("ALMA_NODE_TG_CHATLOG") {
		want = 1
	}
	if n >= 0 && n != want {
		t.Errorf("%d chat log files written in Go, want %d", n, want)
	}
}
