//go:build e2e

package app

// agy draws /skills on its screen only, and its transcript has nothing of
// it: sent from the chat, the chat stayed as it was (X: @_Orion0o). It shows
// the command and, under it, what agy showed; its terminal stays closed.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestE2EHdcAgyPanel(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) { testE2EHdcAgyPanel(t, dark, name) })
	}
}

func testE2EHdcAgyPanel(t *testing.T, dark bool, name string) {
	screen, err := os.ReadFile(filepath.Join("..", "herdr", "testdata", "agy-screens", "report-2026-12-23-skills-panel.txt"))
	if err != nil {
		t.Fatal(err)
	}
	hdcE2EFixture = func(fx *hdcFixture) {
		for i := range fx.Snapshot.Panes {
			if fx.Snapshot.Panes[i].PaneID == "p2" {
				fx.Snapshot.Panes[i].Agent = "agy"
				fx.Snapshot.Panes[i].Session.Agent = "agy" // whose commands they are
				fx.Snapshot.Panes[i].Status = "idle"
			}
		}
		fx.Chats["p2"] = json.RawMessage(`{"page":{"start":0,"end":2,"items":[{"id":"u1","kind":"user","text":"thanks","time":"2026-12-23T06:00:00Z"},{"id":"a1","kind":"assistant","text":"You're welcome.","time":"2026-12-23T06:00:05Z"}]},"queued":[],"settings":{"cwd":"/Users/me/alma"},"home":"/Users/me"}`)
		if fx.Screens == nil {
			fx.Screens = map[string]string{}
		}
		fx.Screens["p2"] = string(screen)
	}
	var prompts atomic.Int32
	hdcE2ERPC = func(method string, params map[string]any) {
		if method == "agent.prompt" {
			prompts.Add(1)
		}
	}
	t.Cleanup(func() { hdcE2EFixture, hdcE2ERPC = nil, nil })
	e := hdcE2ESetup(t, dark)
	e.cur = "p2"
	tt := e.tt
	t.Cleanup(func() {
		if t.Failed() {
			t.Log("texts:", strings.Join(tt.Texts(), " | "))
		}
	})
	tt.Frame()
	e.until(t, "the chat", func() bool { return tt.HasText("You're welcome.") })

	send := func(text string, n int32) {
		t.Helper()
		r := e.find(t, "Attach files") // the textarea is above the toolbar
		tt.ClickAt(r.X+200, r.Y-25)
		e.idle(200 * time.Millisecond)
		tt.Type(text)
		e.idle(300 * time.Millisecond)
		for i := 0; i < 3 && prompts.Load() < n; i++ { // the "/" list may take the first Enter
			tt.Key(0, ui.KeyEnter)
			e.idle(500 * time.Millisecond)
		}
		if got := prompts.Load(); got != n {
			t.Fatalf("%q: %d prompts sent, want %d; texts: %s", text, got, n, strings.Join(tt.Texts(), " | "))
		}
	}
	panel := func() bool {
		return strings.Contains(strings.Join(tt.Texts(), "\n"), "~/.gemini/antigravity-cli/skills/{skill_name}/SKILL.md")
	}
	if panel() {
		t.Fatal("the panel shows before anything was sent")
	}
	send("/skills", 1)
	e.until(t, "the command and its panel", func() bool { return tt.HasText("/skills") && tt.HasText("Shown on the terminal") && panel() })
	tt.Move(640, 5)
	e.idle(900 * time.Millisecond)
	shot(t, tt, "hdc-agy-panel-"+name)

	// A command of agy's that goes to the model is the transcript's to show.
	send("/goal ship it", 2)
	time.Sleep(hdcEchoAfter + 500*time.Millisecond)
	e.idle(500 * time.Millisecond)
	if n := len(tt.FindAll("Shown on the terminal")); n != 1 {
		t.Fatalf("%d commands shown as the terminal's, want /skills only: %s", n, strings.Join(tt.Texts(), " | "))
	}
}
