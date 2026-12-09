package app

import "testing"

// TestBdDockChat: a dock card with a chat still there switches the chat
// beside the dock to it; one whose chat is gone, or never had one, opens
// its details (Discord: edc).
func TestBdDockChat(t *testing.T) {
	cases := []struct {
		name string
		cd   bdCard
		want string
	}{
		{"no chat", bdCard{ID: "1"}, ""},
		{"live", bdCard{ID: "2", Chat: &bdChat{PaneID: "p2", Status: "working"}}, "p2"},
		{"gone", bdCard{ID: "3", Chat: &bdChat{PaneID: "p3", Status: "gone"}}, ""},
		{"no pane", bdCard{ID: "4", Chat: &bdChat{Status: "idle"}}, ""},
	}
	for _, c := range cases {
		if got := bdDockChat(&c.cd); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
