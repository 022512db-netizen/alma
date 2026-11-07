//go:build e2e

package app

import (
	"testing"
	"time"
)

// TestE2EN4SettingsToast: a toast raised by the Settings window (its async
// callbacks while it has the focus) shows in Settings, not the main window;
// with the main window focused it shows there.
func TestE2EN4SettingsToast(t *testing.T) {
	h := w7Start(t, true)
	a := h.a
	reset := func() { w7SwToasts = w7SwToastStack{}; w7SwFocusedHook = nil }
	reset()
	t.Cleanup(reset)
	a.settingsOpen = true
	focused := true
	w7SwFocusedHook = func() bool { return focused }
	h.tab("general")

	a.update(func() { a.showError("N4 settings toast") })
	h.settle(500 * time.Millisecond)
	if _, ok := h.tt.Find("N4 settings toast"); !ok {
		t.Errorf("toast not in the Settings window")
	}
	if _, ok := h.main.Find("N4 settings toast"); ok {
		t.Errorf("toast also in the main window")
	}
	shot(t, h.tt, "n4-settings-toast-light")

	focused = false
	a.update(func() { a.showToast("N4 main toast") })
	h.settle(500 * time.Millisecond)
	if _, ok := h.main.Find("N4 main toast"); !ok {
		t.Errorf("toast not in the main window")
	}
	if _, ok := h.tt.Find("N4 main toast"); ok {
		t.Errorf("main toast drawn in Settings")
	}
}
