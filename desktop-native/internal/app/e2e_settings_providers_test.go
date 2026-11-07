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

// TestE2ESettingsProviders shoots the Providers tab's sub-views, as
// prov-ref.mjs shoots the Electron ones: the Fake provider's card, the
// models section's options dialog, and both add-provider dialogs.
func TestE2ESettingsProviders(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	llm := fakeLLM(t)
	body := fmt.Sprintf(`{"id":"fake","name":"Fake","type":"custom","apiKey":"x","baseURL":%q,"enabled":true,"models":["fake-1"],"apiFormat":"openai-chat"}`, llm)
	if resp, err := http.Post(base+"/api/providers", "application/json", bytes.NewReader([]byte(body))); err == nil {
		resp.Body.Close()
	}

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.SettingsView, 980, 740)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "settings + models", 20*time.Second, tt, func() bool {
		return a.settingsTree != nil && len(a.models) > 0 && a.sw.providersAsked
	})
	// settle advances the tester's clock by d (and at least d of wall
	// time for the server), so animations finish however slow frames are.
	settle := func(d time.Duration) {
		end := time.Now().Add(d)
		for i := time.Duration(0); i < d || time.Now().Before(end); i += 8 * time.Millisecond {
			select {
			case fn := <-p.ch:
				fn()
			default:
			}
			tt.Advance(8 * time.Millisecond)
			tt.Frame()
			time.Sleep(2 * time.Millisecond)
		}
	}
	a.sw.tab = "providers"
	settle(1200 * time.Millisecond)
	// The list loads over the network: wait for the row, not a fixed time.
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); settle(100 * time.Millisecond) {
		if _, ok := tt.Find("Fake"); ok {
			break
		}
	}
	st := pageState[provState](&a.sw, "providers")

	// The Fake custom provider's card (its models load from the fake LLM).
	if r, ok := tt.Find("Fake"); ok {
		tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	} else {
		t.Fatal("no Fake row")
	}
	settle(2500 * time.Millisecond)
	shot(t, tt, "prov-fake")

	// Add Custom Provider dialog.
	if err := tt.Click(provT("settings.providersUi.addCustomProvider")); err != nil {
		t.Fatal(err)
	}
	settle(800 * time.Millisecond)
	shot(t, tt, "prov-custom-dlg")
	st.custom.open = false
	settle(600 * time.Millisecond)

	// Add Custom ACP Provider dialog.
	if err := tt.Click(provT("settings.providersUi.addCustomAcpProvider")); err != nil {
		t.Fatal(err)
	}
	settle(800 * time.Millisecond)
	shot(t, tt, "prov-acp-dlg")
	st.acpDlg.open = false
	settle(600 * time.Millisecond)

	// A built-in provider's card: Anthropic, not yet enabled.
	if r, ok := tt.Find("Anthropic"); ok {
		tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	}
	settle(800 * time.Millisecond)
	shot(t, tt, "prov-anthropic")
}
