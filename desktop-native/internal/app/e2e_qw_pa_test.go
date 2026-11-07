//go:build e2e

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// qwPaSeed adds the fake provider and the two apps (and one run) the
// Electron reference (scratchpad/qw_pa/qw_pa-ref.mjs) seeds.
func qwPaSeed(t *testing.T, base string) (*api.Client, *api.QwPaApp, *api.QwPaApp) {
	ctx := context.Background()
	body, _ := json.Marshal(map[string]any{
		"id": "fake", "name": "Fake", "type": "custom", "apiKey": "x", "baseURL": "http://127.0.0.1:9/v1",
		"enabled": true, "models": []string{"fake-1"}, "apiFormat": "openai-chat",
	})
	resp, err := http.Post(base+"/api/providers", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	c := api.NewClient(base)
	if err := c.UpdateSettings(ctx, map[string]any{"chat": map[string]any{"defaultModel": "fake:fake-1"}}); err != nil {
		t.Fatal(err)
	}
	a1, err := c.QwPaCreate(ctx, map[string]any{
		"name": "Translator", "description": "Translate text into another language", "icon": "🌐",
		"promptTemplate": "Translate {{text}} into {{lang}}.", "model": "fake:fake-1", "enabled": true,
		"placeholders": []map[string]any{
			{"id": "p1", "name": "text", "type": "textarea", "label": "Text", "required": true, "placeholder": "Paste text here"},
			{"id": "p2", "name": "lang", "type": "select", "label": "Language", "required": false, "options": []string{"English", "Japanese", "Chinese"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	a2, err := c.QwPaCreate(ctx, map[string]any{
		"name": "Image Describer", "icon": "🖼️", "promptTemplate": "Describe the image in {{words}} words.", "model": "fake:fake-1", "enabled": false,
		"placeholders": []map[string]any{
			{"id": "q1", "name": "photo", "type": "image", "label": "Photo", "required": true},
			{"id": "q2", "name": "words", "type": "number", "label": "Words", "required": false, "defaultValue": 50},
			{"id": "q3", "name": "detailed", "type": "checkbox", "label": "Detailed", "required": false, "placeholder": "Include small details"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.QwPaExecute(ctx, a1.ID, map[string]any{"text": "Hello world", "lang": "Japanese"}, 0); err != nil {
		t.Fatal(err)
	}
	return c, a1, a2
}

// TestE2EQwPaDialogs shoots the manager (at rest, row hover), the
// history and the editor (at rest, a placeholder expanded, scrolled to
// the end), light and dark, and checks a toggle and a save reach the
// backend.
func TestE2EQwPaDialogs(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	cl, a1, a2 := qwPaSeed(t, base)
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "connect", 20*time.Second, tt, func() bool {
		return a.connected && a.threadsReady && len(a.models) > 0 && a.defaultModel != ""
	})
	a.qwPaOpenManager()
	s := a.qwPa()
	p.until(t, "apps", 10*time.Second, tt, func() bool { return s.loaded && len(s.apps) == 2 && len(a.cmp.models) > 0 })
	for _, scheme := range []string{"light", "dark"} {
		tt.SetDark(scheme == "dark")
		// State set from here rebuilds only when a frame is asked for.
		adv := func(d time.Duration) { tt.Frame(); tt.Advance(d) }
		sh := func(name string) { shot(t, tt, scheme+"-"+name) }
		s.mgrOpen = true
		tt.Move(5, 5)
		adv(800 * time.Millisecond)
		sh("m1-manager")
		r, ok := tt.Find("Translator")
		if !ok {
			t.Fatal("no Translator row")
		}
		tt.Move(640, r.Y+r.H/2)
		adv(400 * time.Millisecond)
		sh("m2-hover")
		a.qwPaOpenHistory(s.apps[0])
		p.until(t, "history", 10*time.Second, tt, func() bool { return s.hist.loaded })
		tt.Move(5, 5) // m2: off the card, as the reference
		adv(800 * time.Millisecond)
		sh("h1-history")
		if _, ok := tt.Find("Show generated prompt"); !ok {
			t.Errorf("%s: history dialog not drawn", scheme)
		}
		s.histOpen = false
		adv(600 * time.Millisecond)
		s.mgrOpen = false
		cp := s.apps[0]
		a.qwPaOpenEditor(&cp)
		tt.Move(5, 5)
		adv(900 * time.Millisecond)
		sh("e1-editor")
		s.ed.expanded = "p1"
		adv(400 * time.Millisecond)
		sh("e2-expanded")
		tt.Move(640, 400)
		tt.Scroll(640, 400, 0, 5000)
		adv(400 * time.Millisecond)
		sh("e3-bottom")
		a.qwPaCloseEditor()
		adv(600 * time.Millisecond)
		s.mgrOpen = false
		adv(600 * time.Millisecond)
	}
	// Toggle and save hit the backend.
	a.qwPaToggle(a2.ID, true)
	p.until(t, "toggle", 10*time.Second, tt, func() bool {
		got, err := cl.QwPaGet(context.Background(), a2.ID)
		return err == nil && got.Enabled
	})
	cp := *a1
	a.qwPaOpenEditor(&cp)
	s.ed.name = "Translator 2"
	a.qwPaSave(s.ed)
	p.until(t, "save", 10*time.Second, tt, func() bool {
		got, err := cl.QwPaGet(context.Background(), a1.ID)
		return err == nil && got.Name == "Translator 2" && len(got.Placeholders) == 2
	})
}

// TestE2EQwPaRunner draws a runner window's view for both apps: the form
// at rest, filled, and after a generate against the unreachable fake
// provider (the error state).
func TestE2EQwPaRunner(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	_, a1, a2 := qwPaSeed(t, base)
	p := &pump{ch: make(chan func(), 4096)}
	main := New()
	main.post = p.post
	child := New()
	child.post = p.post
	r := &qwPaRunner{main: main, child: child, id: a1.ID, app: a1, pics: map[string]*qwPaPic{}}
	tt := ui.NewTester(r.view, qwPaRunW, qwPaRunH)
	tt.SetScale(2)
	child.Connect(base)
	defer child.Close()
	p.until(t, "connect", 20*time.Second, tt, func() bool { return child.connected })
	r2 := &qwPaRunner{main: main, child: child, id: a2.ID, app: a2, pics: map[string]*qwPaPic{}}
	tt2 := ui.NewTester(r2.view, qwPaRunW, qwPaRunH)
	tt2.SetScale(2)
	for _, scheme := range []string{"light", "dark"} {
		tt.SetDark(scheme == "dark")
		tt2.SetDark(scheme == "dark")
		r.clear()
		r.inited = false
		tt.Frame()
		tt.Advance(500 * time.Millisecond)
		shot(t, tt, scheme+"-r1-form")
		// p2: type into the textarea as Playwright's fill() does, so it
		// carries the focus ring the reference shows.
		tt.ClickAt(200, 90)
		tt.Type("Hello world")
		tt.Frame()
		tt.Advance(300 * time.Millisecond)
		if got := *r.strs["p1"]; got != "Hello world" {
			t.Errorf("typed text = %q", got)
		}
		shot(t, tt, scheme+"-r2-filled")
		// p2: the reference clicks Run, which takes the focus off the
		// textarea; a click on empty space does the same here.
		tt.ClickAt(200, 400)
		tt.Frame()
		r.generate()
		p.until(t, "generate ends", 30*time.Second, tt, func() bool {
			tt.Frame()
			return r.threadID != "" && !r.busy && (r.err != "" || r.result() != nil)
		})
		tt.Frame()
		tt.Advance(300 * time.Millisecond)
		shot(t, tt, scheme+"-r3-result")
		tt2.Frame()
		tt2.Advance(500 * time.Millisecond)
		shot(t, tt2, scheme+"-r4-image-form")
	}
}
