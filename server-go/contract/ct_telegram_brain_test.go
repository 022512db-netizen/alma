//go:build contract

package contract

import (
	"encoding/json"
	"fmt"
	"net/http"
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

// The Telegram bot's brain (MessageBridge): the chat → thread mapping, a
// turn started over /ws/threads and its reply, a long reply split into
// paragraphs (contract.sh pins ALMA_TEST_TELEGRAM_SPLIT_DELAY_MS=0), and the
// slash commands, against the in-process Bot API mock (as in B19) and a mock
// LLM. The transcript — the bot's sends, in order — is compared with
// testdata/telegram-brain.golden.txt, recorded from Node. In go mode the
// brain runs in Go (internal/telegrambridge) and Node's TelegramBot only
// preprocesses updates; ALMA_NODE_TELEGRAM=1 keeps the whole bot in Node.
func TestCtTelegramBrain(t *testing.T) {
	c := newClient(t)
	m := ctAuthServer(t)
	ctSandboxHome(t, c)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")

	body := func(r *mockllm.Request) string { return string(r.Body) }
	// The classifiers MessageBridge may ask (when a tool model resolves):
	// no reaction, no commitment.
	llm.On(func(r *mockllm.Request) bool { return strings.Contains(body(r), "single emoji reaction") }, mockllm.Reply{Text: "none"})
	llm.On(func(r *mockllm.Request) bool { return strings.Contains(body(r), `Reply with ONLY \"YES\" or \"NO\"`) }, mockllm.Reply{Text: "NO"})
	llm.On(mockllm.MatchUserText("ctbrain-short"), mockllm.Reply{Text: "Short answer from the mock."})
	long := strings.Join([]string{
		"First paragraph of a long reply, long enough that the whole answer passes two hundred characters.",
		"Second paragraph: the bridge sends each paragraph as its own Telegram message, in order.",
		"Third and last paragraph, sent after the second one.",
	}, "\n\n")
	llm.On(mockllm.MatchUserText("ctbrain-long"), mockllm.Reply{Text: long})

	const api = "/api.telegram.org/bot"
	const token = "321:ct-brain"
	const chat = 4343
	m.json("POST", api+token+"/getMe", 200, map[string]any{"ok": true, "result": map[string]any{"id": 778, "is_bot": true, "first_name": "CT", "username": "ct_brain_bot"}})
	var sendMu sync.Mutex
	sendN := 900
	m.on("POST", api+token+"/sendMessage", func(w http.ResponseWriter, _ *http.Request, _ string) {
		sendMu.Lock()
		sendN++
		id := sendN
		sendMu.Unlock()
		ctAuthWrite(w, 200, map[string]any{"ok": true, "result": map[string]any{"message_id": id}})
	})
	okTrue := func(w http.ResponseWriter, _ *http.Request, _ string) {
		ctAuthWrite(w, 200, map[string]any{"ok": true, "result": true})
	}
	m.on("POST", api+token+"/sendChatAction", okTrue)
	m.on("POST", api+token+"/setMessageReaction", okTrue)

	// The poll hands out one queued batch per getUpdates.
	batches := make(chan []any, 16)
	updateID := 700
	msgID := 30
	send := func(text string) {
		updateID++
		msgID++
		batches <- []any{map[string]any{"update_id": updateID, "message": map[string]any{
			"message_id": msgID, "date": 1, "text": text,
			"chat": map[string]any{"id": chat, "type": "private", "first_name": "Owner"},
			"from": map[string]any{"id": chat, "is_bot": false, "first_name": "Owner", "username": "ct_owner"},
		}}}
	}
	var pollMu sync.Mutex
	polls := 0
	m.on("POST", api+token+"/getUpdates", func(w http.ResponseWriter, r *http.Request, _ string) {
		pollMu.Lock()
		polls++
		pollMu.Unlock()
		select {
		case b := <-batches:
			ctAuthWrite(w, 200, map[string]any{"ok": true, "result": b})
		case <-time.After(300 * time.Millisecond):
			ctAuthWrite(w, 200, map[string]any{"ok": true, "result": []any{}})
		case <-r.Context().Done():
		}
	})
	pollCount := func() int {
		pollMu.Lock()
		defer pollMu.Unlock()
		return polls
	}

	inherit := regexp.MustCompile(`继承自 [^…]*…`)
	// /threads lists the mappings by updated_at, and switching stamps the
	// old and the new one in the same millisecond, so the order of a tie is
	// SQLite's (in Node too): the list is recorded sorted, without numbers.
	list := regexp.MustCompile(`(Your conversations:\\n\\n)(.*?)(\\n\\nUse /thread)`)
	num := regexp.MustCompile(`^\d+\. `)
	norm := func(s string) string {
		s = inherit.ReplaceAllString(ctAuthNormalize(s), "继承自 ID…")
		return list.ReplaceAllStringFunc(s, func(m string) string {
			g := list.FindStringSubmatch(m)
			items := strings.Split(g[2], `\n`)
			for i := range items {
				items[i] = num.ReplaceAllString(items[i], "")
			}
			sort.Strings(items)
			return g[1] + strings.Join(items, " | ") + g[3]
		})
	}
	var lines []string
	sends := func() int { return m.hitCount("POST", api+token+"/sendMessage") }
	// step sends text and records the bot's requests once it has sent want
	// messages (and nothing more for a moment): the sends in order, the
	// typing indicator as one line, anything else sorted.
	var lastBodies []string
	step := func(label, text string, want int) {
		t.Helper()
		lastBodies = nil
		before := sends()
		send(text)
		deadline := time.Now().Add(60 * time.Second)
		for sends() < before+want {
			if time.Now().After(deadline) {
				t.Fatalf("%s: %d of %d sends; requests %v", label, sends()-before, want, m.take())
			}
			time.Sleep(50 * time.Millisecond)
		}
		time.Sleep(1500 * time.Millisecond)
		if n := sends() - before; n != want {
			t.Errorf("%s: %d sends, want %d", label, n, want)
		}
		typing := false
		var other []string
		for _, q := range m.take() {
			switch {
			case strings.HasSuffix(q.Path, "/getUpdates"):
			case strings.HasSuffix(q.Path, "/sendChatAction"):
				typing = true
			case strings.HasSuffix(q.Path, "/sendMessage"):
				lines = append(lines, label+" > "+norm(q.String()))
				lastBodies = append(lastBodies, q.Body)
			default:
				other = append(other, label+" other > "+norm(q.String()))
			}
		}
		sort.Strings(other)
		lines = append(lines, other...)
		lines = append(lines, fmt.Sprintf("%s typing %v", label, typing))
	}

	ctPatchSettingsUndo(t, c, map[string]any{"telegram": map[string]any{
		"enabled": true, "botToken": token, "allowedUserIds": []any{fmt.Sprint(chat)}, "defaultModel": model,
	}})
	deadline := time.Now().Add(30 * time.Second)
	for pollCount() < 2 {
		if time.Now().After(deadline) {
			t.Fatalf("the bot did not poll: %v", m.take())
		}
		time.Sleep(50 * time.Millisecond)
	}
	m.take()

	step("stop idle", "/stop", 1)
	step("threads none", "/threads", 1)
	// The reply is the assistant's whole text: the first chunk comes in the
	// turn's first row (message_added), not as a delta, and a reply built
	// from deltas alone sent "answer from the mock.".
	replyIs := func(label string, want ...string) {
		t.Helper()
		var got []string
		for _, b := range lastBodies {
			var m map[string]any
			if err := json.Unmarshal([]byte(b), &m); err != nil {
				t.Fatalf("%s: %v in %q", label, err, b)
			}
			s, _ := m["text"].(string)
			got = append(got, s)
		}
		if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
			t.Errorf("%s: sent %q, want %q", label, got, want)
		}
	}
	step("short", "hello ctbrain-short", 1)
	replyIs("short", "Short answer from the mock.")
	step("long", "tell me ctbrain-long", 3)
	replyIs("long", strings.Split(long, "\n\n")...)
	step("threads one", "/threads", 1)
	step("new", "/new Second chat", 1)
	step("threads two", "/threads", 1)
	// Back to the first chat, by its number in the list just sent.
	first := regexp.MustCompile(`(\d+)\. Telegram: ct_owner`).FindStringSubmatch(strings.Join(lastBodies, ""))
	if first == nil {
		t.Fatalf("no first chat in %q", lastBodies)
	}
	step("switch", "/thread "+first[1], 1)
	step("threads back", "/threads", 1)
	step("missing", "/thread 9", 1)
	step("unknown", "/frobnicate", 1)

	// The turns ran on the mapped thread with the Telegram default model.
	gens := 0
	for _, r := range llm.Requests() {
		if r.IsGeneration() && strings.Contains(r.LastUserText(), "ctbrain-") {
			gens++
		}
	}
	lines = append(lines, fmt.Sprintf("turns %d", gens))

	got := strings.Join(lines, "\n") + "\n"
	golden := filepath.Join("testdata", "telegram-brain.golden.txt")
	if os.Getenv("CT_UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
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
