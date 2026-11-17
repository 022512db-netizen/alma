package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// Usage shows a model menu beside the period once there are two models;
// picking one asks the server for that model alone, and its numbers
// replace the page's.
func TestUx25UsageFilter(t *testing.T) {
	fxWithLang(t, "en") // restored after: a leaked language breaks later tests
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/usage/stats" {
			w.Write([]byte("{}"))
			return
		}
		mu.Lock()
		asked = append(asked, r.URL.RawQuery)
		mu.Unlock()
		st := api.UsageStats{
			Summary: api.UsageSummary{MessageCount: 7},
			ByModel: []api.UsageByModel{
				{ModelID: "gpt-x", ProviderID: "o", ProviderName: "OpenAI", MessageCount: 4},
				{ModelID: "claude-y", ProviderID: "a", ProviderName: "Anthropic", MessageCount: 3},
			},
		}
		if r.URL.Query().Get("modelId") == "claude-y" {
			st.Summary.MessageCount = 3
			st.ByModel = st.ByModel[1:]
		}
		json.NewEncoder(w).Encode(st)
	}))
	defer srv.Close()

	a := New()
	a.client = api.NewClient(srv.URL)
	a.settingsTree = map[string]any{}
	a.showSettings("usage", "")
	tt := ui.NewTester(a.SettingsView, 980, 900)
	frames := func() {
		for i := 0; i < 30; i++ {
			time.Sleep(5 * time.Millisecond)
			tt.Advance(8 * time.Millisecond)
			tt.Frame()
		}
	}
	frames()
	st := pageState[usSState](&a.sw, "usage")
	if err := tt.Click("All models"); err != nil {
		t.Fatalf("no model menu: %v; %q", err, tt.Texts())
	}
	frames()
	if err := tt.Click("Anthropic / claude-y"); err != nil {
		t.Fatalf("no model in the menu: %v; %q", err, tt.Texts())
	}
	frames()
	if pid, mid := usSParseFilter(st.filter); pid != "a" || mid != "claude-y" {
		t.Fatalf("filter %q", st.filter)
	}
	mu.Lock()
	last := asked[len(asked)-1]
	mu.Unlock()
	if last != "modelId=claude-y&period=month&providerId=a" {
		t.Fatalf("asked %q", last)
	}
	if d := st.stats[usSKey(st.period, st.filter)]; d == nil || d.Summary.MessageCount != 3 {
		t.Fatalf("filtered stats %+v", d)
	}
	if len(st.known) != 2 {
		t.Fatalf("the menu lost models: %d", len(st.known))
	}
}
