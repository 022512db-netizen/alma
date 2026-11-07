//go:build e2e

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"image/png"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// qwE2ESeed upserts the fake provider and makes it the default model.
func qwE2ESeed(t *testing.T) string {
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
		resp, err = http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	c := api.NewClient(base)
	if err := c.UpdateSettings(context.Background(), map[string]any{"chat": map[string]any{"defaultModel": "fake:fake-1"}}); err != nil {
		t.Fatal(err)
	}
	return base
}

func qwE2EWaitReply(t *testing.T, a *App, p *pump, tt *ui.Tester) string {
	p.until(t, "thread created", 10*time.Second, tt, func() bool { return a.current != "" })
	id := a.current
	p.until(t, "assistant reply", 30*time.Second, tt, func() bool {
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
	return id
}

// TestE2EQwQuickChat: the Quick Chat window (600x400) empty, typed and
// after a reply, light and dark, plus hovering Close.
func TestE2EQwQuickChat(t *testing.T) {
	base := qwE2ESeed(t)
	p := &pump{ch: make(chan func(), 4096)}
	main := New()
	main.post = p.post
	main.Connect(base)
	defer main.Close()

	child := New()
	child.post = p.post
	child.qw.quick = true
	child.qw.parent = main
	child.sidebarShown = false
	main.qw.qc = &qwQc{app: child}
	tt := ui.NewTester(child.qwQcView, 600, 400)
	tt.SetScale(2)
	child.Connect(base)
	defer child.Close()
	p.until(t, "connect", 20*time.Second, tt, func() bool {
		return child.connected && main.connected && len(child.models) > 0 && child.defaultModel != ""
	})
	for _, scheme := range []string{"light", "dark"} {
		tt.SetDark(scheme == "dark")
		child.qwQcNewChat()
		tt.Advance(500 * time.Millisecond)
		shot(t, tt, scheme+"-qc-empty")
		child.draft[""] = "Say hi"
		tt.Advance(300 * time.Millisecond)
		shot(t, tt, scheme+"-qc-typed")
		child.draft[""] = ""
		child.send("Say hi")
		qwE2EWaitReply(t, child, p, tt)
		shot(t, tt, scheme+"-qc-done")
		tt.Move(578, 19) // the Close button (566.5+11.4, 7.5+11.4)
		tt.Advance(300 * time.Millisecond)
		shot(t, tt, scheme+"-qc-hover-close")
		tt.Move(1, 300)
	}
	// fromQuickChat rides on the send payload.
	if !child.qwQuickChat() || main.qwQuickChat() {
		t.Error("qwQuickChat flags wrong")
	}
}

// TestE2EQwShare: the Share window (900x700) with a seeded turn: all
// selected (preview), timestamps on, none selected; light and dark.
func TestE2EQwShare(t *testing.T) {
	base := qwE2ESeed(t)
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.qwShareView, 900, 700)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "connect", 20*time.Second, tt, func() bool { return a.connected && len(a.models) > 0 && a.defaultModel != "" })
	a.send("Say hi")
	id := qwE2EWaitReply(t, a, p, tt)
	// Electron's share window gets the thread once its generated title is in
	// (the fake LLM's non-streamed reply, "Say hi"), as the reference does.
	p.until(t, "generated title", 15*time.Second, tt, func() bool {
		ts := a.states[id]
		return ts != nil && ts.data != nil && ts.data.Title != api.NewThreadTitle && ts.data.Title != ""
	})
	a.qwShareOpen(id)
	s := a.qw.share
	if s == nil || len(s.msgs) != 2 || s.count() != 2 {
		t.Fatalf("share state: %+v", s)
	}
	waitPreview := func() {
		p.until(t, "preview", 10*time.Second, tt, func() bool { return !s.busy && s.bmp != nil })
		tt.Advance(200 * time.Millisecond)
		tt.Frame()
	}
	for _, scheme := range []string{"light", "dark"} {
		tt.SetDark(scheme == "dark")
		tt.Frame()
		waitPreview()
		shot(t, tt, scheme+"-share-all")
		s.stamp = true
		tt.Frame()
		waitPreview()
		shot(t, tt, scheme+"-share-stamp")
		s.stamp = false
		s.sel = map[string]bool{}
		tt.Frame()
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		shot(t, tt, scheme+"-share-none")
		if !tt.HasText("No messages selected") {
			t.Errorf("empty preview text missing: %v", tt.Texts())
		}
		for _, m := range s.msgs {
			s.sel[m.ID] = true
		}
	}
	img, h := a.qwShareRender(s, 2)
	if img == nil || h < 100 || img.Bounds().Dx() != 1600 {
		t.Fatalf("export %v h=%d", img.Bounds(), h)
	}
	if dir := os.Getenv("ALMA_E2E_SHOTS"); dir != "" {
		var buf bytes.Buffer
		_ = png.Encode(&buf, img)
		_ = os.WriteFile(dir+"/share-export.png", buf.Bytes(), 0o644)
	}
	t.Logf("export height %d, file %s", h, qwShareFilename())
}
