//go:build e2e

package app

// agy keeps a refused turn out of its transcript: the chat reads the
// warning off the screen and shows it under the message sent.

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestE2EHdcAgyFailure(t *testing.T) {
	for _, dark := range []bool{false, true} {
		hdcAgyFailureCase(t, dark)
	}
}

func hdcAgyFailureCase(t *testing.T, dark bool) {
	rule := strings.Repeat("─", 80)
	screen := strings.Join([]string{
		"      ▄▀▀▄        Antigravity CLI 1.5.10",
		"     ▀▀▀▀▀▀       Gemini 3.8 Flash (High)",
		rule,
		"> 测试一下",
		"⚠ This service has been disabled in this account for violation of Terms of Service. Please submit an appeal to continue using this product.",
		"Error ID: 19fb867c-c336-456b-b6cd-69ba8552f134-1",
		rule,
		">",
		rule,
		"? for shortcuts                       auto · Gemini 3.8 Flash · high",
	}, "\n")
	hdcE2EFixture = func(fx *hdcFixture) {
		for i := range fx.Snapshot.Panes {
			if fx.Snapshot.Panes[i].PaneID == "p2" {
				fx.Snapshot.Panes[i].Agent = "agy"
			}
		}
		fx.Chats["p2"] = json.RawMessage(`{"page":{"start":0,"end":1,"items":[{"id":"u1","kind":"user","text":"测试一下","time":"2026-11-17T09:00:00Z"}]},"queued":[],"settings":{"cwd":"/Users/me/alma"},"home":"/Users/me"}`)
		if fx.Screens == nil {
			fx.Screens = map[string]string{}
		}
		fx.Screens["p2"] = screen
	}
	t.Cleanup(func() { hdcE2EFixture = nil })
	e := hdcE2ESetup(t, dark)
	e.cur = "p2"
	tt := e.tt
	tt.Frame()
	e.until(t, "agy's error", func() bool { return tt.HasText("Error ID: 19fb867c-c336-456b-b6cd-69ba8552f134-1") })
	msg := e.find(t, "测试一下")
	row := e.find(t, "Error ID: 19fb867c-c336-456b-b6cd-69ba8552f134-1")
	if row.Y <= msg.Y {
		t.Errorf("the error (y %v) is not under the message sent (y %v)", row.Y, msg.Y)
	}
	tt.Move(640, 5)
	e.idle(600 * 1e6)
	shot(t, tt, "hdc-agy-failure-"+map[bool]string{false: "light", true: "dark"}[dark])
}
