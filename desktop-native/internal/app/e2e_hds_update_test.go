//go:build e2e

package app

import (
	"testing"
	"time"
)

// The herdr sidebar with an update downloaded: the Restart to update badge
// at its foot, where the Alma sidebar has it, gone once nothing waits; the
// Settings button beside it stays.
func TestE2EHdsUpdateBadge(t *testing.T) {
	t.Cleanup(func() { aboutUpd = aboutUpdate{} })
	for _, dark := range []bool{false, true} {
		scheme := "light"
		if dark {
			scheme = "dark"
		}
		aboutUpd = aboutUpdate{status: "update-downloaded", version: "0.4.1122"}
		e := hdcE2ESetup(t, dark)
		tt := e.tt
		e.until(t, "working transcript", func() bool { return tt.HasText("Keep the ledger merge-only") })
		e.until(t, "update badge", func() bool { return tt.HasText("Restart to update") })
		tt.Move(640, 5)
		e.idle(1200 * time.Millisecond)
		shot(t, tt, "hds-update-"+scheme)

		r := e.find(t, "Restart to update")
		if r.X > 266 {
			t.Fatalf("badge at %v: not in the herdr sidebar", r)
		}
		aboutUpd.status = ""
		e.until(t, "no badge", func() bool { return !tt.HasText("Restart to update") })
		shot(t, tt, "hds-update-none-"+scheme)
		// Alma's side is on as well, and Settings stays at the foot
		// (Discord: Ray — it went with Alma's sidebar on switching).
		settings := false
		for _, r := range tt.FindAll("Settings") {
			settings = settings || r.X < 266
		}
		if !settings {
			t.Fatal("no Settings button in the herdr sidebar with Alma on")
		}
	}
}
