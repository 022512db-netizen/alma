package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// A window picked on the card is the open chat's alone; "Use for all chats"
// puts it on the model, and the model's own value follows the model again
// (Discord: tangcuyu).
func TestCVWindowIsTheChatsOwn(t *testing.T) {
	var mu sync.Mutex
	window, fail := 1_000_000.0, false
	var threadPuts, modelPuts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/providers":
			_ = json.NewEncoder(w).Encode([]api.ProvConfig{{ID: "oa", Name: "OA", Type: "openai", Enabled: true, Models: []string{"gpt-5"},
				AvailableModels: []map[string]any{{"id": "gpt-5", "capabilityOverrides": map[string]any{"contextWindow": window}}}}})
		case r.Method == http.MethodPut && r.URL.Path == "/api/providers/oa/models":
			modelPuts = append(modelPuts, string(b))
			window = 400_000
			_ = json.NewEncoder(w).Encode(api.ProvConfig{ID: "oa"})
		case r.Method == http.MethodPut && r.URL.Path == "/api/threads/t1":
			if fail {
				http.Error(w, `{"error":"no"}`, 500)
				return
			}
			threadPuts = append(threadPuts, string(b))
			_ = json.NewEncoder(w).Encode(api.Thread{ID: "t1"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	updates := make(chan func(), 64)
	a := &App{ctx: context.Background(), client: api.NewClient(srv.URL), post: func(fn func()) { updates <- fn }, defaultModel: "oa:gpt-5", current: "t1"}
	a.threads = []api.Thread{
		{ID: "t1", Metadata: json.RawMessage(`{"gtdStatus":"inbox","contextWindows":{"other:m":1000}}`)},
		{ID: "t2"},
	}
	a.states = map[string]*threadState{"t1": {id: "t1", data: &api.ThreadWithMessages{Thread: a.threads[0]}}}
	p := theme.Light()
	const all = "Use for all chats"
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Width(cvGaugeW).FillHeight().Background(p.Popover).Padding(12).Children(func() { a.cvWinRow(c, p) })
	}, cvGaugeW, 90)
	tt.SetScale(2)
	drain := func(what string, until func() bool) {
		t.Helper()
		end := time.Now().Add(5 * time.Second)
		for {
			mu.Lock()
			ok := until()
			mu.Unlock()
			if ok && !a.cv.win.busy && !a.cv.win.stale {
				break
			}
			if time.Now().After(end) {
				t.Fatalf("%s: timed out: %+v, threads %v, models %v", what, a.cv.win, threadPuts, modelPuts)
			}
			select {
			case fn := <-updates:
				fn()
			default:
				time.Sleep(5 * time.Millisecond)
			}
			tt.Advance(8 * time.Millisecond)
			tt.Frame()
		}
		tt.Frame()
	}
	// pick clicks a chip and returns the windows the chat then has.
	pick := func(label string) string {
		t.Helper()
		n := len(threadPuts)
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		drain(label, func() bool { return len(threadPuts) > n })
		var body struct {
			Metadata      map[string]json.RawMessage `json:"metadata"`
			SkipUpdatedAt bool                       `json:"skipUpdatedAt"`
		}
		if err := json.Unmarshal([]byte(threadPuts[len(threadPuts)-1]), &body); err != nil || !body.SkipUpdatedAt || len(body.Metadata) != 1 {
			t.Fatalf("%s: PUT %s", label, threadPuts[len(threadPuts)-1])
		}
		return string(body.Metadata[cvChatWindowsKey])
	}

	drain("load", func() bool { return a.cv.win.loaded })
	if a.cv.win.override != 1_000_000 || tt.HasText(all) {
		t.Fatalf("at first: %+v", a.cv.win)
	}
	if got := pick("200K"); got != `{"oa:gpt-5":200000,"other:m":1000}` {
		t.Fatalf("200K stored %s", got)
	}
	if n, own := a.cvWindows(); n != 200_000 || !own || !tt.HasText(all) || len(modelPuts) != 0 {
		t.Fatalf("after 200K: %d %v, models %v", n, own, modelPuts)
	}
	if n, ok := a.cvChatWindow("t2", "oa:gpt-5"); ok {
		t.Fatalf("the other chat has %d", n)
	}
	if !strings.Contains(string(a.states["t1"].data.Thread.Metadata), "200000") || !strings.Contains(string(a.threads[0].Metadata), `"gtdStatus":"inbox"`) {
		t.Fatalf("kept %s and %s", a.states["t1"].data.Thread.Metadata, a.threads[0].Metadata)
	}
	tt.Move(1, 1)
	for range 40 { // the chips' fades
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	cvWinShot(t, tt, "cv-win-chat-1-own")

	// The other chat shows the model's.
	a.current = "t2"
	tt.Frame()
	tt.Frame()
	if n, own := a.cvWindows(); n != 1_000_000 || own || tt.HasText(all) {
		t.Fatalf("the other chat: %d %v", n, own)
	}
	a.current = "t1"
	tt.Frame()
	tt.Frame()

	if got := pick("Auto"); got != `{"oa:gpt-5":0,"other:m":1000}` {
		t.Fatalf("Auto stored %s", got)
	}
	if n, own := a.cvWindows(); n != 0 || !own {
		t.Fatalf("after Auto: %d %v", n, own)
	}
	if got := pick("1M"); got != `{"other:m":1000}` || tt.HasText(all) {
		t.Fatalf("the model's own value stored %s", got)
	}

	// For all chats: the model's override, and the chat follows it.
	pick("400K")
	n := len(threadPuts)
	if err := tt.Click(all); err != nil {
		t.Fatal(err)
	}
	drain("for all", func() bool { return len(modelPuts) == 1 && len(threadPuts) > n })
	if !strings.Contains(modelPuts[0], `"contextWindow":400000`) || a.cv.win.override != 400_000 || tt.HasText(all) {
		t.Fatalf("for all: %v %+v", modelPuts, a.cv.win)
	}
	if n, ok := a.cvChatWindow("t1", "oa:gpt-5"); ok {
		t.Fatalf("the chat still has its own %d", n)
	}
	cvWinShot(t, tt, "cv-win-chat-2-all")

	// Not saved: the card goes back and says so.
	mu.Lock()
	fail = true
	mu.Unlock()
	if err := tt.Click("200K"); err != nil {
		t.Fatal(err)
	}
	drain("failure", func() bool { return a.cv.gaugeErr != "" })
	if n, own := a.cvWindows(); n != 400_000 || own {
		t.Fatalf("after a failure: %d %v", n, own)
	}
}
