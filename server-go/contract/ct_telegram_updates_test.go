//go:build contract

package contract

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// TelegramBot.handleUpdate's preprocessing, moved to Go slice by slice
// (server-go/PLAN.md "Telegram handleUpdate in Go"): each slice's updates
// go through the B16/B19 Bot API mock, and the bot's requests, in order, are
// compared with a golden recorded from Node. In go mode the slice runs in
// Go (internal/telegrambridge/update.go) and the server log says so; its
// kill switch (ALMA_NODE_TG_<X>=1) and go-proxy keep it in Node.

// tgUpdates is a Telegram bot on the mock, polled by the server.
type tgUpdates struct {
	t     *testing.T
	c     *ctClient
	m     *ctAuthMock
	token string
	api   string

	batches  chan []any
	updateID int
	mu       sync.Mutex
	polls    int
	lines    []string
	norm     func(string) string
}

func newTGUpdates(t *testing.T, token string, botID int, allowed []any, extra map[string]any) *tgUpdates {
	t.Helper()
	c := newClient(t)
	m := ctAuthServer(t)
	ctSandboxHome(t, c)
	h := &tgUpdates{t: t, c: c, m: m, token: token, api: "/api.telegram.org/bot" + token, batches: make(chan []any, 16), updateID: 5000, norm: ctAuthNormalize}
	m.json("POST", h.api+"/getMe", 200, map[string]any{"ok": true, "result": map[string]any{"id": botID, "is_bot": true, "first_name": "CT", "username": "ct_upd_bot"}})
	sendN := 1200
	var sendMu sync.Mutex
	sent := func(w http.ResponseWriter, _ *http.Request, _ string) {
		sendMu.Lock()
		sendN++
		id := sendN
		sendMu.Unlock()
		ctAuthWrite(w, 200, map[string]any{"ok": true, "result": map[string]any{"message_id": id}})
	}
	okTrue := func(w http.ResponseWriter, _ *http.Request, _ string) {
		ctAuthWrite(w, 200, map[string]any{"ok": true, "result": true})
	}
	m.on("POST", h.api+"/sendMessage", sent)
	for _, p := range []string{"sendChatAction", "setMessageReaction", "answerCallbackQuery", "editMessageText", "editMessageReplyMarkup"} {
		m.on("POST", h.api+"/"+p, okTrue)
	}
	m.on("POST", h.api+"/getUpdates", func(w http.ResponseWriter, r *http.Request, _ string) {
		h.mu.Lock()
		h.polls++
		h.mu.Unlock()
		select {
		case b := <-h.batches:
			ctAuthWrite(w, 200, map[string]any{"ok": true, "result": b})
		case <-time.After(300 * time.Millisecond):
			ctAuthWrite(w, 200, map[string]any{"ok": true, "result": []any{}})
		case <-r.Context().Done():
		}
	})
	tg := map[string]any{"enabled": true, "botToken": token, "allowedUserIds": allowed}
	for k, v := range extra {
		tg[k] = v
	}
	ctPatchSettingsUndo(t, c, map[string]any{"telegram": tg})
	deadline := time.Now().Add(30 * time.Second)
	for h.pollCount() < 2 {
		if time.Now().After(deadline) {
			t.Fatalf("the bot did not poll: %v", m.take())
		}
		time.Sleep(50 * time.Millisecond)
	}
	m.take()
	return h
}

func (h *tgUpdates) pollCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.polls
}

// update makes one update with a fresh update_id.
func (h *tgUpdates) update(kind string, v map[string]any) map[string]any {
	h.updateID++
	return map[string]any{"update_id": h.updateID, kind: v}
}

// step delivers batch and records the bot's requests once want of them
// (polls aside) arrived and nothing more came for a moment.
func (h *tgUpdates) step(label string, want int, batch ...any) {
	h.t.Helper()
	h.batches <- batch
	var got []ctAuthReq
	deadline := time.Now().Add(30 * time.Second)
	quiet := time.Now()
	for {
		for _, q := range h.m.take() {
			if strings.HasSuffix(q.Path, "/getUpdates") {
				continue
			}
			got = append(got, q)
			quiet = time.Now()
		}
		if len(got) >= want && time.Since(quiet) > 1500*time.Millisecond {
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
	for _, q := range got {
		h.lines = append(h.lines, label+" > "+h.norm(q.String()))
	}
	if len(got) == 0 {
		h.lines = append(h.lines, label+" > (nothing)")
	}
}

func (h *tgUpdates) record(line string) { h.lines = append(h.lines, line) }

// golden compares the transcript with testdata/<name>.
func (h *tgUpdates) golden(name string) {
	h.t.Helper()
	got := strings.Join(h.lines, "\n") + "\n"
	golden := filepath.Join("testdata", name)
	if os.Getenv("CT_UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			h.t.Fatal(err)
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
			h.t.Errorf("line %d:\n got %.2000s\nwant %.2000s", i+1, g, w)
			break
		}
	}
	h.t.Fatalf("differs from %s; got:\n%s", golden, got)
}

// logCount counts the server log's lines matching re ("" log: -1).
func tgLogCount(t *testing.T, re *regexp.Regexp) int {
	t.Helper()
	data := os.Getenv("ALMA_CT_DATA")
	if data == "" {
		return -1
	}
	b, err := os.ReadFile(filepath.Join(filepath.Dir(data), "server.log"))
	if err != nil {
		t.Fatalf("server log: %v", err)
	}
	return len(re.FindAllIndex(b, -1))
}

// tgSliceInGo is whether a slice runs in Go in this run: go mode, its kill
// switch off.
func tgSliceInGo(env string) bool {
	return os.Getenv("ALMA_CT_SERVER") == "go" && os.Getenv(env) != "1" && os.Getenv("ALMA_NODE_TELEGRAM") != "1"
}

// Slice 1, callback_query routing: inline keyboard presses reach the model
// picker (mp:, ms:, mb, an expired ms:), a press without data or without
// its message is dropped, and a redelivered batch is not handled twice.
func TestCtTelegramUpdatesCallback(t *testing.T) {
	llm := ctLLM(t)
	const chat = 6161
	h := newTGUpdates(t, "654:ct-upd-cb", 991, []any{fmt.Sprint(chat)}, nil)
	_, model := ctProvider(t, h.c, llm, "custom")
	pid := model[:strings.Index(model, ":")]
	pidRe := regexp.MustCompile(regexp.QuoteMeta(pid))
	h.norm = func(s string) string { return pidRe.ReplaceAllString(ctAuthNormalize(s), "<pid>") }

	from := map[string]any{"id": chat, "is_bot": false, "first_name": "Owner", "username": "ct_owner"}
	msg := map[string]any{"message_id": 500, "date": 1, "chat": map[string]any{"id": chat, "type": "private"}}
	cb := func(id, data string, withMsg bool) map[string]any {
		q := map[string]any{"id": id, "from": from, "chat_instance": "ci"}
		if data != "" {
			q["data"] = data
		}
		if withMsg {
			q["message"] = msg
		}
		return h.update("callback_query", q)
	}

	first := cb("cq-1", "mp:"+pid, true)
	h.step("provider", 2, first)
	h.step("model", 2, cb("cq-2", "ms:"+pid+":0", true))
	s := h.c.get("/api/settings").Want(200).Obj()
	h.record("defaultModel " + pidRe.ReplaceAllString(str(tgGet(s, "telegram", "defaultModel")), "<pid>"))
	h.step("back", 2, cb("cq-3", "mb", true))
	h.step("expired", 1, cb("cq-4", "ms:ct-gone:3", true))
	h.step("dropped", 0, cb("cq-5", "", true), cb("cq-6", "mp:"+pid, false))
	// Telegram redelivers a batch it already gave: the seen set drops it.
	h.step("redelivered", 0, first)
	h.step("after", 2, cb("cq-7", "mp:"+pid, true))
	h.golden("telegram-updates-callback.golden.txt")

	n := tgLogCount(t, regexp.MustCompile(`\[TelegramBrain\] callback_query cq-\d handled in Go`))
	want := 0
	if tgSliceInGo("ALMA_NODE_TG_CALLBACK") {
		want = 5
	}
	if n >= 0 && n != want {
		t.Errorf("%d callbacks handled in Go, want %d", n, want)
	}
}

func tgGet(v any, keys ...string) any {
	for _, k := range keys {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[k]
	}
	return v
}
