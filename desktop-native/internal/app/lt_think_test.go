package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// Live translation covers the thinking as it does the reply (Discord:
// jujuxia): a finished paragraph of English reasoning shows its
// translation under it, bilingual.
func TestLiveTranslateThinking(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/translate/live" {
			w.WriteHeader(404)
			return
		}
		var in struct {
			Segments []string `json:"segments"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		out := api.LiveTranslation{}
		for _, s := range in.Segments {
			tr := "译文：" + strings.Fields(s)[0]
			out.Translations = append(out.Translations, &tr)
			out.Skipped = append(out.Skipped, false)
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	defer srv.Close()

	a, ts := liveApp()
	ch := make(chan func(), 64)
	a.post = func(fn func()) { ch <- fn }
	a.client = api.NewClient(srv.URL)
	a.settingsTree = map[string]any{"liveTranslation": map[string]any{"mode": ltBilingual, "source": ltAuto, "target": "zh-Hans"}}
	a.handleEvent(ev("thread_generating", map[string]any{"id": "t1", "isGenerating": true}))
	a.handleEvent(ev("message_added", mustMsg("u1", "user", "why does it flicker", 0)))
	m := mustMsg("a1", "assistant", "", 1)
	m.Message.Parts = []api.Part{{Type: "reasoning", State: "streaming",
		Text: "Considering the reset broadcast, the sidebar re-sorts the list whenever a thread stops generating.\n\nNow I should look at"}}
	a.handleEvent(ev("message_added", m))
	_ = ts
	tt := ui.NewTester(a.View, 1200, 800)
	deadline := time.After(10 * time.Second)
	for !tt.HasText("译文：Considering") {
		select {
		case fn := <-ch:
			fn()
		case <-time.After(20 * time.Millisecond):
		case <-deadline:
			st := a.lt()
			t.Fatalf("the thinking was not translated: got %v seen %d queue %d skip %v: %v", st.got, len(st.seen), len(st.queue), st.skip, tt.Texts())
		}
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
	}
}
