package app

import "testing"

// ui.largeWindowCorners keeps the 26px corners where the system rounds
// windows less (16 on macOS 27): the first window reads it at launch, and
// a change in Settings moves the window radius and every concentric card
// with it.
func TestN1LargeWindowCorners(t *testing.T) {
	if !n1LargeCornersOffered() {
		t.Skip("the setting is for macOS 26 and later")
	}
	oldSys, oldOn := n1SystemRadius, n1LargeCorners
	defer func() { n1SystemRadius, n1LargeCorners = oldSys, oldOn }()
	n1SystemRadius, n1LargeCorners = 16, false

	N1LaunchCorners(`{"ui":{"largeWindowCorners":true}}`)
	if got := n1MacWindowRadius(); got != 26 {
		t.Fatalf("launched with large corners: radius %d, want 26", got)
	}
	if got := n1WindowCardRadius(); got != 26-sidebarMargin {
		t.Errorf("sidebar card %v, want %v", got, 26-sidebarMargin)
	}

	a := &App{}
	a.n1SyncCorners() // settings not in yet: the launch value stays
	if !n1LargeCorners {
		t.Fatal("n1SyncCorners before the settings arrived dropped the launch value")
	}
	a.settingsTree = map[string]any{"ui": map[string]any{"largeWindowCorners": false}}
	a.n1SyncCorners()
	if got := n1MacWindowRadius(); got != 16 {
		t.Fatalf("turned off: radius %d, want the system's 16", got)
	}
	a.settingsTree = map[string]any{"ui": map[string]any{}} // reset to default
	a.n1SyncCorners()
	if n1LargeCorners {
		t.Fatal("default is the system's corners")
	}
	N1LaunchCorners(`{"ui":{}}`)
	if got := n1MacWindowRadius(); got != 16 {
		t.Errorf("launched without the setting: radius %d, want 16", got)
	}
}
