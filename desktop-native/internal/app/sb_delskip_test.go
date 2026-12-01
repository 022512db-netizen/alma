package app

import (
	"path/filepath"
	"testing"
)

// "Don't ask again" on the delete confirm sticks; Settings turns it back on.
func TestSbDelConfirmPref(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	if !sbDelConfirmOn() {
		t.Fatal("deleting a chat asks first by default")
	}
	sbDelConfirmSet(false)
	if sbDelConfirmOn() {
		t.Fatal("Don't ask again did not stick")
	}
	sbDelConfirmSet(true)
	if !sbDelConfirmOn() {
		t.Fatal("Settings could not turn the confirm back on")
	}
}
