//go:build e2e

package app

import (
	"testing"
	"time"
)

// TestE2EA1Main drives the main-window gaps a1 closed: the new-chat
// suggestion pills, the generation-error banner (a fake provider that
// refuses connections), and the message menu's References item.
func TestE2EA1Main(t *testing.T) {
	a, tt, p, _ := pjE2ESetup(t)

	// Home: activity suggestion pills under the composer.
	s := a.a1()
	s.suggSeq++ // drop the sandbox fetch in flight (it returns none)
	s.sugg, s.suggAt, s.suggLoading = []string{"Draft the weekly report"}, time.Now(), false
	pjSettle(p, t, tt, 900*time.Millisecond)
	if !tt.HasText("Draft the weekly report") {
		t.Fatalf("suggestion pill missing: %v", tt.Texts())
	}
	shot(t, tt, "a1-1-home-suggestions")

	// Send: the fake provider fails, the banner shows the formatted error.
	a.cmpCreateAndSend("hello from a1", nil)
	p.until(t, "generation error", 30*time.Second, tt, func() bool {
		ts := a.states[a.current]
		return a.current != "" && ts != nil && ts.lastError != "" && !a.generating[a.current]
	})
	pjSettle(p, t, tt, 500*time.Millisecond)
	if !tt.HasText("Generation error") {
		ts := a.states[a.current]
		t.Fatalf("banner title missing (lastError=%q generating=%v): %v", ts.lastError, a.generating[a.current], tt.Texts())
	}
	shot(t, tt, "a1-2-generation-error")

	// Message menu → References opens the message-references dialog.
	ts := a.states[a.current]
	var userID string
	if ts.data != nil {
		for _, m := range ts.data.Messages {
			if m.Role() == "user" {
				userID = m.ID
			}
		}
	}
	if userID == "" {
		t.Fatal("no user message")
	}
	a.msgMenu = userID
	pjSettle(p, t, tt, 600*time.Millisecond)
	if !tt.HasText("References") {
		t.Fatalf("References item missing: %v", tt.Texts())
	}
	shot(t, tt, "a1-3-message-menu")
	if err := tt.Click("References"); err != nil {
		t.Fatal(err)
	}
	pjSettle(p, t, tt, 600*time.Millisecond)
	if !a.pj().msgRefs.open {
		t.Fatal("message references dialog did not open")
	}
	shot(t, tt, "a1-4-message-refs")

	// Dismissing the banner clears the thread's error.
	a.msgMenu = ""
	a.pj().msgRefs.open = false
	pjSettle(p, t, tt, 300*time.Millisecond)
	ts.lastError = ""
	pjSettle(p, t, tt, 300*time.Millisecond)
	if tt.HasText("Generation error") {
		t.Fatal("banner still shown after clearing")
	}
}
