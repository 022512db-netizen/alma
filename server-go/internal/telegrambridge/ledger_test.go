package telegrambridge

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func quietLedger(t *testing.T, path string) (*ledger, *[]string) {
	t.Helper()
	var logs []string
	l := newLedger(path, func(f string, a ...any) { logs = append(logs, fmt.Sprintf(f, a...)) })
	t.Cleanup(func() {
		l.mu.Lock()
		if l.timer != nil {
			l.timer.Stop()
		}
		l.closed = true
		l.mu.Unlock()
	})
	return l, &logs
}

func TestLedgerLoadKeepsFreshEntriesInJSOrder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "groups", "state.json")
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	now := nowMS()
	state := fmt.Sprintf(`{"lastBotReplyTime":{"-200":%d,"5":1},
"groupHistory":{"-200":[{"from":"a","text":"old","isBot":false,"timestamp":1},{"from":"b","text":"new","isBot":false,"timestamp":%d,"extra":[1]}],
"-100":[{"from":"c","text":"stale","isBot":false,"timestamp":2}],"7":[{"from":"d","text":"dm","isBot":true,"timestamp":%d}]},
"ownerUsername":"boss","savedAt":"x"}`, now, now, now)
	if err := os.WriteFile(path, []byte(state), 0o644); err != nil {
		t.Fatal(err)
	}
	l, logs := quietLedger(t, path)
	if got := strings.Join(*logs, "|"); got != "[TelegramBrain] group ledger loaded: 2 reply times, 2 group histories" {
		t.Fatalf("log = %q", got)
	}
	v := jsonx.MarshalString(l.view(0, false))
	// Object.entries: the integer-like key "7" comes first, then insertion order.
	want := fmt.Sprintf(`{"history":[[7,[{"from":"d","text":"dm","isBot":true,"timestamp":%d}]],[-200,[{"from":"b","text":"new","isBot":false,"timestamp":%d,"extra":[1]}]]],"lastBotReply":[[5,1],[-200,%d]],"ownerUsername":"boss"}`, now, now, now)
	if v != want {
		t.Fatalf("view\n got %s\nwant %s", v, want)
	}
}

func TestLedgerWritesMirrorTelegramBot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "groups", "state.json")
	l, _ := quietLedger(t, path)
	for i := 0; i < 55; i++ {
		l.add(-1, obj("from", "u", "text", fmt.Sprintf("m%d", i), "isBot", false, "messageId", float64(i)))
	}
	l.add(-1, obj("from", "u", "text", "[audio: x.ogg]", "isBot", false))
	l.add(-1, obj("from", "v", "text", "[audio: y.ogg]", "isBot", false))
	l.voice(-1, "u", "hello")
	l.replied(-1)
	l.learnOwner("boss")
	l.learnOwner("")

	l.mu.Lock()
	h := l.history[-1]
	l.mu.Unlock()
	if len(h) != groupHistoryMax {
		t.Fatalf("len = %d", len(h))
	}
	if got := h[len(h)-2].Val("text"); got != "🎤 \"hello\"" {
		t.Fatalf("voice: %v", got)
	}
	if h[len(h)-1].Val("text") != "[audio: y.ogg]" || h[len(h)-1].Has("messageId") {
		t.Fatalf("last: %s", h[len(h)-1])
	}

	l.write()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	out := regexp.MustCompile(`("timestamp": |"-1": )\d+`).ReplaceAllString(string(data), "$1<ts>")
	out = regexp.MustCompile(`"savedAt": "\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z"`).ReplaceAllString(out, `"savedAt": "<iso>"`)
	if !strings.HasPrefix(out, "{\n  \"lastBotReplyTime\": {\n    \"-1\": <ts>\n  },\n  \"groupHistory\": {\n    \"-1\": [\n      {\n        \"from\": \"u\",\n        \"text\": \"m27\",\n        \"isBot\": false,\n        \"timestamp\": <ts>,\n        \"messageId\": 27\n      },") {
		t.Fatalf("state.json:\n%s", out[:min(len(out), 400)])
	}
	if !strings.HasSuffix(out, "  },\n  \"ownerUsername\": \"boss\",\n  \"savedAt\": \"<iso>\"\n}") {
		t.Fatalf("state.json tail:\n%s", out[max(0, len(out)-200):])
	}
	if n := strings.Count(out, `"from"`); n != stateSaveKeep {
		t.Fatalf("saved %d entries", n)
	}
}

func TestLedgerSaveIsDebouncedAndFlushedOnClose(t *testing.T) {
	path := filepath.Join(t.TempDir(), "groups", "state.json")
	l := newLedger(path, func(string, ...any) {})
	l.replied(-5)
	if _, err := os.Stat(path); err == nil {
		t.Fatal("written before the debounce")
	}
	l.close()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"ownerUsername": null`) || !strings.Contains(string(data), `"groupHistory": {}`) {
		t.Fatalf("state.json:\n%s", data)
	}
	l.replied(-6) // after close: no timer
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.timer != nil {
		t.Fatal("saved after close")
	}
}

func TestLedgerOpView(t *testing.T) {
	l, _ := quietLedger(t, "")
	l.op(obj("call", "add", "chatId", float64(-1), "from", "a", "text", "x", "isBot", false))
	l.op(obj("call", "add", "chatId", float64(-2), "from", "b", "text", "y", "isBot", true))
	v := l.op(obj("call", "view", "chatId", float64(-2))).(*jsonx.Object)
	h := v.Val("history").([]any)
	if len(h) != 1 || h[0].([]any)[0] != float64(-2) || v.Val("ownerUsername") != nil {
		t.Fatalf("view = %s", v)
	}
	all := l.op(obj("call", "view")).(*jsonx.Object)
	if n := len(all.Val("history").([]any)); n != 2 {
		t.Fatalf("all = %s", all)
	}
	if l.op(obj("call", "nope")) != nil {
		t.Fatal("unknown call answered")
	}
}
