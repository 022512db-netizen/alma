//go:build e2e

package app

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// frE2ESetup seeds the fake provider, connects an App and sends one turn,
// leaving the thread open and settled.
func frE2ESetup(t *testing.T) (*App, *ui.Tester, *pump) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	llm := fakeLLM(t)
	body, _ := json.Marshal(map[string]any{
		"id": "fake", "name": "Fake", "type": "custom", "apiKey": "x", "baseURL": llm,
		"enabled": true, "models": []string{"fake-1"}, "apiFormat": "openai-chat",
	})
	resp, err := http.Post(base+"/api/providers", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		req, _ := http.NewRequest(http.MethodPut, base+"/api/providers/fake", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if resp, err = http.DefaultClient.Do(req); err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	sb, _ := json.Marshal(map[string]any{"chat": map[string]any{"defaultModel": "fake:fake-1"}})
	req, _ := http.NewRequest(http.MethodPut, base+"/api/settings", bytes.NewReader(sb))
	req.Header.Set("Content-Type", "application/json")
	if resp, err = http.DefaultClient.Do(req); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	a.Connect(base)
	p.until(t, "connect", 20*time.Second, tt, func() bool {
		return a.connected && a.threadsReady && len(a.models) > 0 && a.defaultModel != ""
	})
	a.send("Say hi")
	p.until(t, "thread created", 10*time.Second, tt, func() bool { return a.current != "" })
	id := a.current
	p.until(t, "reply", 30*time.Second, tt, func() bool {
		ts := a.states[id]
		if ts == nil || ts.data == nil || a.generating[id] {
			return false
		}
		for _, m := range ts.data.Messages {
			if m.Role() == "assistant" && strings.Contains(messageText(&m), "fmt.Println") {
				return true
			}
		}
		return false
	})
	tt.Advance(3 * time.Second)
	return a, tt, p
}

// TestE2EFrReveal shoots the launch reveal, startReveal(true): the
// sidebar at 50ms, the buttons at 400ms, the content at 750ms and the
// composer at 1100ms after the start, each fading over 300ms; on Windows
// the window controls fade with the buttons.
func TestE2EFrReveal(t *testing.T) {
	gwmGOOS = "windows"
	defer func() { gwmGOOS = "darwin" }()
	a, tt, _ := frE2ESetup(t)
	defer a.Close()
	tt.Move(1200, 700)
	a.frRevealStartFast()
	tt.Frame() // the reveal's start frame: all hidden
	shot(t, tt, "fr-reveal-0")
	at := 0
	for _, ms := range []int{200, 550, 900, 1250, 1500} {
		tt.Advance(time.Duration(ms-at) * time.Millisecond)
		at = ms
		shot(t, tt, "fr-reveal-"+itoaFr(ms))
	}
	if a.cgReveal().hidden {
		t.Error("reveal still running after 1500ms")
	}
}

// TestE2EFrPalette shoots the palette's entrance: frost ramping with the
// open progress.
func TestE2EFrPalette(t *testing.T) {
	a, tt, _ := frE2ESetup(t)
	defer a.Close()
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
			tt.SetDark(true)
			tt.Advance(time.Second)
		}
		tt.Move(700, 60)
		tt.Frame()
		tt.Key(ui.Cmd, ui.KeyF)
		tt.Advance(50 * time.Millisecond)
		shot(t, tt, "fr-pal-"+name+"-50")
		tt.Advance(51 * time.Millisecond)
		shot(t, tt, "fr-pal-"+name+"-100")
		tt.Advance(50 * time.Millisecond)
		shot(t, tt, "fr-pal-"+name+"-150")
		tt.Advance(1000 * time.Millisecond)
		shot(t, tt, "fr-pal-"+name+"-rest")
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		shot(t, tt, "fr-pal-"+name+"-closed")
		tt.Advance(300 * time.Millisecond)
	}
}

func itoaFr(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
