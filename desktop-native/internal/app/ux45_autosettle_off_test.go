package app

import (
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// A thread opted out from the menu stays out of auto-settle; the menu item
// shows only while auto-settle is on, and flips back.
func TestUx45AutoSettleOff(t *testing.T) {
	a, _ := liveApp()
	now := time.Now()
	old := now.Add(-10 * 24 * time.Hour).UTC().Format(time.RFC3339)
	a.threads = append(a.threads, api.Thread{ID: "keep", Title: "Keep", UpdatedAt: old})
	a.goneThreads = map[string]bool{}
	a.threadsReady = true
	keep := func() *api.Thread { return a.threadByID("keep") }
	if _, ok := a.ux45Label(keep()); ok {
		t.Fatal("offered while auto-settle is off")
	}
	a.settingsTree = map[string]any{"chat": map[string]any{"autoSettleDays": float64(7)}}
	if lbl, ok := a.ux45Label(keep()); !ok || lbl != "Don't mark Done when inactive" {
		t.Fatalf("label %q %v", lbl, ok)
	}
	a.ux45Toggle(keep())
	if lbl, _ := a.ux45Label(keep()); lbl != "Mark Done when inactive" {
		t.Fatalf("after opting out: %q", lbl)
	}
	for _, id := range a.ux25AutoSettle(now) {
		if id == "keep" {
			t.Fatal("an opted-out thread was settled")
		}
	}
	a.ux45Toggle(keep())
	found := false
	for _, id := range a.ux25AutoSettle(now) {
		found = found || id == "keep"
	}
	if !found {
		t.Fatal("opted back in, yet not settled")
	}
}
