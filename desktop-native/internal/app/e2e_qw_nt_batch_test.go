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

// qwNtE2EOverviewLLM is fakeLLM whose reply ends with the hidden
// <alma_notification> overview the server's notification_protocol asks for.
func qwNtE2EOverviewLLM(t *testing.T, reply string) string {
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
			Stream bool `json:"stream"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if !req.Stream {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"id":"x","object":"chat.completion","created":1,"model":"fake-1","choices":[{"index":0,"message":{"role":"assistant","content":"Fix login"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fl := w.(http.Flusher)
		chunk := func(delta, finish string) {
			d, _ := json.Marshal(delta)
			fin := "null"
			if finish != "" {
				fin = `"` + finish + `"`
			}
			fmt.Fprintf(w, "data: {\"id\":\"x\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"fake-1\",\"choices\":[{\"index\":0,\"delta\":{\"content\":%s},\"finish_reason\":%s}]}\n\n", d, fin)
			fl.Flush()
		}
		for _, wd := range strings.SplitAfter(reply, " ") {
			chunk(wd, "")
			time.Sleep(10 * time.Millisecond)
		}
		chunk("", "stop")
		fmt.Fprint(w, "data: [DONE]\n\n")
		fl.Flush()
	})
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return "http://" + ln.Addr().String() + "/v1"
}

// TestE2EQwNtOverview: with server-patches/notify-events.patch, a reply's
// background notification is the model-written overview, not the first
// paragraph; the overview never reaches the stored reply.
func TestE2EQwNtOverview(t *testing.T) {
	qwNtE2EReset(t)
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	llm := qwNtE2EOverviewLLM(t, "Looked into it.\n\nThe crash came from a nil session.\n\n<alma_notification>Fixed the login crash; 3 files changed and typecheck passes.</alma_notification>")
	body, _ := json.Marshal(map[string]any{
		"id": "fake", "name": "Fake", "type": "custom", "apiKey": "x", "baseURL": llm,
		"enabled": true, "models": []string{"fake-1"}, "apiFormat": "openai-chat",
	})
	resp, err := http.Post(base+"/api/providers", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if err := api.NewClient(base).UpdateSettings(context.Background(), map[string]any{"chat": map[string]any{"defaultModel": "fake:fake-1"}}); err != nil {
		t.Fatal(err)
	}
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1200, 800)
	a.Connect(base)
	defer a.Close()
	p.until(t, "connect", 20*time.Second, tt, func() bool { return a.connected && len(a.models) > 0 && a.defaultModel != "" })
	a.send("Fix login")
	p.until(t, "notification", 30*time.Second, tt, func() bool { return qwNtTop() != nil })
	if n := qwNtTop().n; n.Message != "Fixed the login crash; 3 files changed and typecheck passes." {
		t.Fatalf("reply notification = %q (want the overview)", n.Message)
	}
	if ts := a.states[a.current]; ts != nil && ts.data != nil {
		for _, m := range ts.data.Messages {
			if strings.Contains(messageText(&m), "alma_notification") {
				t.Errorf("overview leaked into the reply: %q", messageText(&m))
			}
		}
	}
}

// TestE2EQwNtEvents: generation_completed with channelMapped raises
// nothing; an inbox_mail_batch frame raises one notification for the
// batch, replaces pending per-item windows, and from then on inbox_item_new
// alone raises nothing; notify:false is silent.
func TestE2EQwNtEvents(t *testing.T) {
	qwNtE2EReset(t)
	served := qwNtServerBatches
	t.Cleanup(func() { qwNtServerBatches = served; qwNtMail = map[string]*qwNtMailBatch{} })
	qwNtServerBatches = false
	a := New()
	ev := func(typ string, data any) {
		b, _ := json.Marshal(data)
		a.qwNtOnEvent(api.Event{Type: typ, Data: b})
	}
	ev("generation_completed", map[string]any{"threadId": "t1", "assistantMessageId": "m1", "channelMapped": true, "notificationOverview": "x"})
	time.Sleep(200 * time.Millisecond)
	if qwNtTop() != nil {
		t.Fatalf("channel-mapped thread notified: %+v", qwNtTop().n)
	}
	// A per-item window opened before the first batch frame is replaced.
	ev("inbox_item_new", map[string]any{"accountId": "acc", "accountName": "Work", "from": "Ada <a@x>", "subject": "Hi"})
	if qwNtMail["acc"] == nil {
		t.Fatal("per-item window not opened")
	}
	ev("inbox_mail_batch", map[string]any{"accountId": "acc", "accountName": "Work", "notify": true,
		"mails": []map[string]string{{"from": "Ada <a@x>", "subject": "Hi"}, {"from": "Bob <b@x>", "subject": "Yo"}}})
	if qwNtMail["acc"] != nil || !qwNtServerBatches {
		t.Fatal("batch frame did not take over")
	}
	if qwNtTop() == nil || qwNtTop().n.Title != "Work" || !strings.Contains(qwNtTop().n.Message, "Bob") || !strings.HasPrefix(qwNtTop().n.Message, "2 ") {
		t.Fatalf("batch notification = %+v", qwNtTop())
	}
	n := len(qwNt.queue) + len(qwNt.visible)
	ev("inbox_item_new", map[string]any{"accountId": "acc", "accountName": "Work", "from": "Cy <c@x>", "subject": "Later"})
	if qwNtMail["acc"] != nil {
		t.Error("per-item window used after the server batches")
	}
	ev("inbox_mail_batch", map[string]any{"accountId": "acc", "accountName": "Work", "notify": false,
		"mails": []map[string]string{{"from": "Cy <c@x>", "subject": "Later"}}})
	if len(qwNt.queue)+len(qwNt.visible) != n {
		t.Errorf("notify:false raised a notification")
	}
}
