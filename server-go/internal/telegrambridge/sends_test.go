package telegrambridge

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

type sendRec struct {
	mu    sync.Mutex
	calls []string
	reply func(method string) (any, error)
}

func (r *sendRec) send(_ context.Context, brain, method string, body []byte) (any, error) {
	r.mu.Lock()
	r.calls = append(r.calls, brain+" "+method+" "+string(body))
	r.mu.Unlock()
	return r.reply(method)
}

func (r *sendRec) take() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.calls
	r.calls = nil
	return out
}

func parsed(t *testing.T, s string) any {
	t.Helper()
	v, err := jsonx.Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// G13d: the brain's sends, composed as TelegramBot's methods compose them.
func TestGoBotCallG13d(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	rec := &sendRec{reply: func(method string) (any, error) {
		if method == "sendMessage" {
			return parsed(t, `{"ok":true,"result":{"message_id":77}}`), nil
		}
		return parsed(t, `{"ok":true,"result":true}`), nil
	}}
	s := New(Config{Logf: func(string, ...any) {}, Send: rec.send})
	b := newBot(s, "br")
	long := strings.Repeat("é", 4100) + "\n"
	cases := []struct {
		method string
		args   []any
		want   string // "" : Node's
		result string
	}{
		{"sendMessage", []any{int64(5), "hi\nthere", nil, int64(9), nil}, `br sendMessage {"chat_id":5,"text":"hi\nthere","reply_parameters":{"message_id":9}}`, "77"},
		{"sendMessage", []any{int64(5), long, nil, nil, int64(3)}, `br sendMessage {"chat_id":5,"text":"` + strings.Repeat("é", 4096) + `","message_thread_id":3}`, "77"},
		{"sendMessage", []any{int64(-100), "group", nil, nil, nil}, "", ""},
		{"sendMessage", []any{int64(5), "md", "MarkdownV2", nil, nil}, "", ""},
		{"sendMessageWithInlineKeyboard", []any{int64(5), "pick", []any{[]any{obj("text", "a", "callback_data", "mp:a")}}}, `br sendMessage {"chat_id":5,"text":"pick","reply_markup":{"inline_keyboard":[[{"text":"a","callback_data":"mp:a"}]]}}`, "77"},
		{"sendMessageWithInlineKeyboard", []any{int64(-5), "pick", []any{}}, "", ""},
		{"editMessageWithInlineKeyboard", []any{int64(-5), int64(8), "t", []any{}}, `br editMessageText {"chat_id":-5,"message_id":8,"text":"t","reply_markup":{"inline_keyboard":[]}}`, "true"},
		{"answerCallbackQuery", []any{"cq", nil}, `br answerCallbackQuery {"callback_query_id":"cq"}`, "null"},
		{"answerCallbackQuery", []any{"cq", "No"}, `br answerCallbackQuery {"callback_query_id":"cq","text":"No"}`, "null"},
		{"sendChatAction", []any{int64(5), "typing", nil}, `br sendChatAction {"chat_id":5,"action":"typing"}`, "null"},
		{"sendChatAction", []any{int64(-5), "typing", int64(4)}, `br sendChatAction {"chat_id":-5,"action":"typing","message_thread_id":4}`, "null"},
		{"sendChatAction", []any{int64(-5), "typing", nil}, "", ""},
		{"setReaction", []any{int64(-5), float64(8), "👍"}, `br setMessageReaction {"chat_id":-5,"message_id":8,"reaction":[{"type":"emoji","emoji":"👍"}]}`, "true"},
		{"goFirstGrapheme", []any{"x"}, "", ""},
	}
	for _, c := range cases {
		v, handled, err := b.goBotCall(c.method, c.args)
		calls := rec.take()
		if c.want == "" {
			if handled || len(calls) != 0 {
				t.Fatalf("%s %v: handled in Go %v", c.method, c.args, calls)
			}
			continue
		}
		if !handled || err != nil || len(calls) != 1 || calls[0] != c.want || string(jsonx.Marshal(v)) != c.result {
			t.Fatalf("%s: %v %v %v %s", c.method, handled, err, calls, jsonx.Marshal(v))
		}
	}
	// sendMessage's reply line and lastBotReplyTime.
	day := time.Now().UTC().Format("2006-01-02")
	data, err := os.ReadFile(filepath.Join(home, ".config", "alma", "chats", "5_"+day+".log"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 || !strings.HasSuffix(lines[0], "] [msg:77] [Alma]: hi there") || !strings.HasSuffix(lines[1], "] [msg:77] [Alma]: "+strings.Repeat("é", 500)) {
		t.Fatalf("chat log %q", lines)
	}
	if _, ok := s.ledger().lastReply[5]; !ok {
		t.Fatal("no lastBotReply")
	}

	// Failures: Node's answers.
	rec.reply = func(string) (any, error) { return nil, errors.New("fetch failed") }
	if v, h, err := b.goBotCall("setReaction", []any{int64(5), int64(1), "x"}); !h || err != nil || v != false {
		t.Fatalf("setReaction failed: %v %v %v", v, h, err)
	}
	if _, h, err := b.goBotCall("sendChatAction", []any{int64(5), "typing", nil}); !h || err != nil {
		t.Fatalf("sendChatAction failed: %v %v", h, err)
	}
	if _, h, err := b.goBotCall("sendMessage", []any{int64(5), "x", nil, nil, nil}); !h || err == nil {
		t.Fatalf("sendMessage failed: %v %v", h, err)
	}
	rec.reply = func(string) (any, error) { return parsed(t, `{"ok":false,"description":"Bad"}`), nil }
	if v, h, err := b.goBotCall("sendMessage", []any{int64(5), "x", nil, nil, nil}); !h || err != nil || v != nil {
		t.Fatalf("sendMessage not ok: %v %v %v", v, h, err)
	}
	if v, h, _ := b.goBotCall("setReaction", []any{int64(5), int64(1), "x"}); !h || v != false {
		t.Fatalf("setReaction not ok: %v", v)
	}
	rec.reply = func(string) (any, error) { return nil, ErrSendDefer }
	if _, h, _ := b.goBotCall("sendChatAction", []any{int64(5), "typing", nil}); h {
		t.Fatal("a deferred send was handled")
	}
	rec.take()

	// Kill switches.
	for _, env := range []string{EnvNodeSend, "ALMA_NODE_CHANNEL_TELEGRAM", "ALMA_NODE_GEN_REGISTRY"} {
		t.Setenv(env, "1")
		if _, h, _ := b.goBotCall("setReaction", []any{int64(5), int64(1), "x"}); h || len(rec.take()) != 0 {
			t.Fatalf("%s: sent from Go", env)
		}
		t.Setenv(env, "")
	}
	for _, env := range []string{EnvNodeLedger, EnvNodeChatLog} {
		t.Setenv(env, "1")
		if _, h, _ := b.goBotCall("sendMessage", []any{int64(5), "x", nil, nil, nil}); h {
			t.Fatalf("%s: sendMessage from Go", env)
		}
		t.Setenv(env, "")
	}
}
