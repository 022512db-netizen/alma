package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// An ACP agent with no models yet asks the agent for its list when its
// card shows, and switches the whole list on, so the chat's model menu
// has Command Code's models once its key is pasted (Discord: ndemonctur).
func TestProvACPModelsArriveOn(t *testing.T) {
	var mu sync.Mutex
	fetches, saved := 0, []string(nil)
	enabled := "[]"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch p := strings.TrimSuffix(r.URL.Path, "/"); {
		case r.Method == http.MethodGet && p == "/api/providers":
			w.Write([]byte(`[{"id":"command-code-acp","name":"Command Code (ACP)","type":"acp","apiKey":"k","acpCommand":"commandcode","acpArgs":["acp"],"enabled":true,"models":` + enabled + `}]`))
		case r.Method == http.MethodPost && p == "/api/providers/command-code-acp/models/fetch":
			fetches++
			w.Write([]byte(`{"models":[{"id":"claude-sonnet-5-5","name":"Claude Sonnet 5.5"},{"id":"gpt-6.2-sol","name":"GPT-6.2 Sol"}]}`))
		case r.Method == http.MethodPut && p == "/api/providers/command-code-acp/models":
			var body struct{ Models []string }
			json.NewDecoder(r.Body).Decode(&body)
			saved = body.Models
			b, _ := json.Marshal(body.Models)
			enabled = string(b)
			w.Write([]byte(`{}`))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()
	a := New()
	a.client = api.NewClient(srv.URL)
	a.settingsTree = map[string]any{}
	a.showSettings("providers", "")
	tt := ui.NewTester(a.SettingsView, 1080, 1000)
	a.sw.tab = "providers"
	defer a.Close()
	for i := 0; i < 400; i++ {
		a.provState().active = "command-code-acp"
		time.Sleep(2 * time.Millisecond)
		tt.Advance(8 * time.Millisecond)
		tt.Frame()
		mu.Lock()
		done := saved != nil
		mu.Unlock()
		if done && i > 100 {
			break
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if fetches != 1 {
		t.Fatalf("asked the agent %d times, want once", fetches)
	}
	if strings.Join(saved, ",") != "claude-sonnet-5-5,gpt-6.2-sol" {
		t.Fatalf("switched on %v, want the agent's two models", saved)
	}
}
