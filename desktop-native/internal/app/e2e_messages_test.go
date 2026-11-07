//go:build e2e

// Message-row shots against the Electron references of
// scratchpad/msgref (same seeded threads, same interactions, same names).
package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestE2EMsgRows(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	llm := fakeLLM(t)
	ctx := context.Background()
	body, _ := json.Marshal(map[string]any{
		"id": "fake", "name": "Fake", "type": "custom", "apiKey": "x", "baseURL": llm,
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
	raw, err := os.ReadFile("testdata/messages_seed.json")
	if err != nil {
		t.Fatal(err)
	}
	// Raw, so that the inputs keep their key order (the rail's object is
	// the first short string in it).
	if _, err := c.ImportData(ctx, map[string]any{"version": 1, "data": json.RawMessage(raw)}); err != nil {
		t.Fatal(err)
	}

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

	for _, scheme := range []string{"light", "dark"} {
		a.themeSetting = scheme
		tt.SetDark(scheme == "dark")
		a.msgUI = msgUIState{}
		sh := func(name string) {
			if only := os.Getenv("MSG_ONLY"); only != "" && !strings.Contains(name, only) {
				return
			}
			shot(t, tt, scheme+"-"+name)
		}
		rest := func() {
			tt.Move(640, 20)
			tt.Advance(700 * time.Millisecond)
		}
		open := func(id string) {
			a.msgUI = msgUIState{}
			a.openThread(id)
			p.until(t, "thread "+id, 10*time.Second, tt, func() bool {
				ts := a.states[id]
				return ts != nil && ts.data != nil && len(ts.data.Messages) > 0
			})
			rest()
		}
		click := func(s string) bool {
			if err := tt.Click(s); err != nil {
				t.Logf("%s: %v", scheme, err)
				return false
			}
			return true
		}
		// row clicks the text of a rail row (its verb or object).
		row := func(s string) bool {
			r, ok := tt.Find(s)
			if !ok {
				t.Logf("%s: no row %q", scheme, s)
				return false
			}
			tt.ClickAt(r.X+2, r.Y+r.H/2)
			return true
		}

		open("msg-a")
		sh("a-rest")
		if r, ok := findContaining(tt, "tools used"); ok {
			tt.Move(r.X+150, r.Y+r.H/2)
			tt.Advance(400 * time.Millisecond)
			sh("a-hdr-hover")
		}
		if r, ok := findContaining(tt, "Done. The build passes"); ok {
			tt.Move(r.X+10, r.Y+r.H/2)
			tt.Advance(400 * time.Millisecond)
			sh("a-msg-hover")
		}
		if click("Expand activity") {
			if scheme == "light" {
				for _, ms := range []int{60, 120, 180} {
					tt.Advance(60 * time.Millisecond)
					sh("a-rail-in-" + itoa(ms))
				}
			}
			rest()
			sh("a-rail")
			if r, ok := tt.Find("Build the project"); ok {
				tt.Move(r.X+10, r.Y+r.H/2)
				tt.Advance(400 * time.Millisecond)
				sh("a-row-hover")
			}
			for _, st := range []struct{ name, text string }{{"a-bash", "Build the project"}, {"a-edit", "Edited"}, {"a-read", "Read"}} {
				if row(st.text) {
					rest()
					sh(st.name)
					row(st.text)
					rest()
				}
			}
			if click("Timeline view") {
				rest()
				sh("a-grouped")
				if click("exploring phase") {
					rest()
					sh("a-avatar")
				}
			}
		}

		open("msg-b")
		sh("b-rest")
		if click("Context Compacted") {
			rest()
			sh("b-compact-open")
			click("Context Compacted")
		}
		open("msg-b")
		if click("Expand activity") {
			rest()
			sh("b-thought")
		}

		open("msg-c")
		sh("c-rest")
		if click("Expand activity") {
			tt.Advance(400 * time.Millisecond)
			row("npm run deploy")
			tt.Advance(400 * time.Millisecond)
			row("mcp github create issue")
			rest()
			sh("c-rail")
		}
	}
}
