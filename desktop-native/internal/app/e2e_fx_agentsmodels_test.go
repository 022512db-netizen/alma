//go:build e2e

package app

import (
	"bytes"
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestE2EFxAgentsModels: the Agents page's model list follows a provider
// added while the page is open (/ws/providers), as useProviders does.
func TestE2EFxAgentsModels(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	llm := fakeLLM(t)
	addProv := func(id string) {
		body := fmt.Sprintf(`{"id":%q,"name":%q,"type":"custom","apiKey":"x","baseURL":%q,"enabled":true,"models":["fake-1"],"apiFormat":"openai-chat"}`, id, id, llm)
		resp, err := http.Post(base+"/api/providers", "application/json", bytes.NewReader([]byte(body)))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	addProv("fake")
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.SettingsView, 980, 740)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "settings", 20*time.Second, tt, func() bool { return a.settingsTree != nil })
	a.sw.tab = "agents"
	ag := func() *agState { st, _ := a.sw.pages["agents"].(*agState); return st }
	p.until(t, "agents models", 20*time.Second, tt, func() bool { st := ag(); return st != nil && st.modelsAsked && !st.loading })
	// A marker list: the sandbox's providers may list no models; the
	// re-fetch replaces whatever is shown.
	ag().models = []chModelOpt{{value: "marker"}}
	addProv("fake2")
	p.until(t, "refetched models", 20*time.Second, tt, func() bool {
		ms := ag().models
		return len(ms) == 0 || ms[0].value != "marker"
	})
}
