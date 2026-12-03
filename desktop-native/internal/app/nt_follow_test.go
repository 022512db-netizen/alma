package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// TestQwNtStaySetting: with Settings > General's "Keep notifications on
// screen", a card has no auto-dismiss; a newer one takes its place when
// the stack is full, and an approval card (Sticky) is never pushed out
// (Discord: Sloan).
func TestQwNtStaySetting(t *testing.T) {
	chime, speak, use, maxV := qwNtChime, qwNtSpeak, hdnUseSystem, qwNtMaxVisible
	qwNtChime, qwNtSpeak = func() {}, func(*App, string) {}
	hdnUseSystem = func() bool { return false }
	qwNtMaxVisible = 1 // Windows' single card
	qwNt = qwNtManager{}
	t.Cleanup(func() {
		qwNtChime, qwNtSpeak, hdnUseSystem, qwNtMaxVisible = chime, speak, use, maxV
		qwNt = qwNtManager{}
	})
	a := New()

	a.qwNtNotify(qwNtNotification{Title: "Off"})
	if it := qwNt.visible[0]; it.life != qwNtDefaultLife || it.kept {
		t.Fatalf("switch off: life %v kept %v, want the 5s default", it.life, it.kept)
	}
	qwNt = qwNtManager{}

	a.settingsTree = map[string]any{"general": map[string]any{"notificationsStay": true}}
	a.qwNtNotify(qwNtNotification{Title: "First"})
	first := qwNt.visible[0]
	if first.life != 0 || !first.kept {
		t.Fatalf("switch on: life %v kept %v, want it kept", first.life, first.kept)
	}
	a.qwNtNotify(qwNtNotification{Title: "Second"})
	if !first.exiting || len(qwNt.visible) != 1 || qwNt.visible[0].n.Title != "Second" || len(qwNt.queue) != 0 {
		t.Fatalf("a newer card did not take the kept one's place: exiting %v, %d visible, %d queued", first.exiting, len(qwNt.visible), len(qwNt.queue))
	}

	qwNt = qwNtManager{}
	a.qwNtNotify(qwNtNotification{Title: "Approve?", Sticky: true})
	ask := qwNt.visible[0]
	a.qwNtNotify(qwNtNotification{Title: "Later"})
	if ask.exiting {
		t.Fatal("a card that waits for an answer was pushed out")
	}
}

func TestHdsFollowSpace(t *testing.T) {
	snap := herdr.Snapshot{
		Workspaces: []herdr.Workspace{{ID: "a", Label: "A"}, {ID: "b", Label: "B", Also: []string{"b2"}}},
		Panes:      []herdr.Pane{{ID: "pa", WorkspaceID: "a"}, {ID: "pb", WorkspaceID: "b"}, {ID: "pb2", WorkspaceID: "b2"}},
	}
	for _, tc := range []struct {
		cur, pane, want string
		ok              bool
	}{
		{"a", "pa", "", false},   // already shown
		{"a", "pb", "b", true},   // Sloan: a Working row of B, the filter on A
		{"a", "pb2", "b", true},  // folded into B: B, not the folded id
		{"b", "pb2", "", false},  // B shows its folded workspaces' tabs
		{"b2", "pb", "", false},  // a stale folded id stands for B
		{"a", "gone", "", false}, // unknown pane
	} {
		got, ok := hdsFollowSpace(snap, tc.cur, tc.pane)
		if got != tc.want || ok != tc.ok {
			t.Errorf("cur %s pane %s: %q %v, want %q %v", tc.cur, tc.pane, got, ok, tc.want, tc.ok)
		}
	}
}
