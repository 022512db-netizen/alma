//go:build e2e

package app

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestE2EContinueTurn: a turn that failed partway offers Continue on its
// error, and Continue asks for the rest without typing anything.
func TestE2EContinueTurn(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	llm := fakeLLM(t)
	put := func(method, path string, body any) {
		b, _ := json.Marshal(body)
		r, _ := http.NewRequest(method, base+path, bytes.NewReader(b))
		r.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	put("POST", "/api/providers", map[string]any{"id": "fake", "name": "Fake", "type": "custom", "apiKey": "x", "baseURL": llm,
		"enabled": true, "models": []string{"fake-1"}, "apiFormat": "openai-chat"})
	put("PUT", "/api/settings", map[string]any{"chat": map[string]any{"defaultModel": "fake:fake-1"},
		"onboarding": map[string]any{"dismissed": true, "permissionsDismissed": true}})

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "connect", 20*time.Second, tt, func() bool { return a.connected && a.threadsReady && len(a.models) > 0 })

	answered := func(n int) func() bool {
		return func() bool {
			ts := a.states[a.current]
			if a.current == "" || ts == nil || ts.data == nil || len(ts.data.Messages) < n {
				return false
			}
			return ts.data.Messages[len(ts.data.Messages)-1].Role() == "assistant" && !a.generating[a.current]
		}
	}
	a.send("hello")
	p.until(t, "reply", 30*time.Second, tt, answered(2))
	ts := a.states[a.current]
	ts.lastError = "The model stopped answering (stream timed out)."
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		p.until(t, "banner", 5*time.Second, tt, func() bool { return tt.HasText("Generation error") })
		name := "light"
		if dark {
			name = "dark"
		}
		shot(t, tt, "ct-1-error-"+name)
	}
	tt.SetDark(false)
	if err := tt.Click("Continue"); err != nil {
		t.Fatalf("%v: %v", err, tt.Texts())
	}
	if ts.lastError != "" {
		t.Fatal("Continue left the error up")
	}
	p.until(t, "continued", 30*time.Second, tt, answered(4))
	if u := ts.data.Messages[2]; u.Role() != "user" || messageText(&u) != "Continue" {
		t.Fatalf("sent %q", messageText(&u))
	}
	shot(t, tt, "ct-2-continued")
}
