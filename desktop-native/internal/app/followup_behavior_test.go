package app

import "testing"

// chat.followUpBehavior: the send key queues (default) or steers a
// running reply, ⌘↩ (steerOnce) does the other, QuickChat always steers.
func TestFollowUpBehavior(t *testing.T) {
	a, _ := liveApp()
	a.cmpInit()
	steers := func(flip bool) bool {
		a.cmp.steerOnce = flip
		defer func() { a.cmp.steerOnce = false }()
		return a.cmpFollowUpSteers()
	}
	for _, tc := range []struct {
		name         string
		tree         map[string]any
		enter, cmdCR bool
	}{
		{"unset", nil, false, true},
		{"queue", map[string]any{"chat": map[string]any{"followUpBehavior": "queue"}}, false, true},
		{"steer", map[string]any{"chat": map[string]any{"followUpBehavior": "steer"}}, true, false},
		{"junk", map[string]any{"chat": map[string]any{"followUpBehavior": 3.0}}, false, true},
	} {
		a.settingsTree = tc.tree
		if got := steers(false); got != tc.enter {
			t.Errorf("%s: Enter steers=%v, want %v", tc.name, got, tc.enter)
		}
		if got := steers(true); got != tc.cmdCR {
			t.Errorf("%s: ⌘↩ steers=%v, want %v", tc.name, got, tc.cmdCR)
		}
		if a.followUpSteerDefault() != tc.enter {
			t.Errorf("%s: the streaming button's label disagrees with Enter", tc.name)
		}
	}
	a.qw.quick = true
	a.settingsTree = nil
	if !steers(false) || !steers(true) {
		t.Error("QuickChat did not steer")
	}
	if settingsDefaults["chat.followUpBehavior"] != "queue" {
		t.Errorf("default %v", settingsDefaults["chat.followUpBehavior"])
	}
	found := false
	for _, p := range settingsResetPaths["chat"] {
		found = found || p == "chat.followUpBehavior"
	}
	if !found {
		t.Error("Restore defaults leaves the follow-up setting")
	}
}
