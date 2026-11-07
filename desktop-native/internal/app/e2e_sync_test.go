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

// TestE2ESync changes settings and providers behind the app's back, as
// another client would, and waits for /ws/settings and /ws/providers to
// bring the change in.
func TestE2ESync(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 800)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "settings", 20*time.Second, tt, func() bool { return a.settingsTree != nil && a.connected })
	// Let the sync sockets connect.
	start := time.Now()
	p.until(t, "sync sockets", 5*time.Second, tt, func() bool { return time.Since(start) > time.Second })

	req := func(method, path, body string) {
		r, err := http.NewRequest(method, base+path, bytes.NewReader([]byte(body)))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode >= 300 {
			t.Fatalf("%s %s: %d", method, path, resp.StatusCode)
		}
	}

	req("PUT", "/api/settings", `{"ui":{"sidebarMode":"gtd"}}`)
	p.until(t, "settings_updated", 10*time.Second, tt, func() bool { return a.sidebarMode == "gtd" })
	req("PUT", "/api/settings", `{"ui":{"sidebarMode":"simple"}}`)
	p.until(t, "settings_updated back", 10*time.Second, tt, func() bool { return a.sidebarMode == "simple" })

	llm := fakeLLM(t)
	id := fmt.Sprintf("sync%d", time.Now().UnixNano()%1e6)
	req("POST", "/api/providers", fmt.Sprintf(`{"id":%q,"name":"Sync","type":"custom","apiKey":"x","baseURL":%q,"enabled":true,"models":["sync-1"],"apiFormat":"openai-chat"}`, id, llm))
	hasModel := func() bool {
		for _, m := range a.models {
			if m.ID == id+":sync-1" || m.ProviderID == id {
				return true
			}
		}
		return false
	}
	p.until(t, "provider_created → models", 10*time.Second, tt, hasModel)
	req("DELETE", "/api/providers/"+id, "")
	p.until(t, "provider_deleted → models", 10*time.Second, tt, func() bool { return !hasModel() })
}
