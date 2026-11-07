package app

import "testing"

// TestTTSPlayerShared: the message Read aloud, the settings voice Test and
// spoken notifications share one player (lib/ttsPlayer.ts), so a Test
// click stops a read-aloud in progress.
func TestTTSPlayerShared(t *testing.T) {
	a := &App{}
	if a.ttsPlayer() != a.ttsPlayer() {
		t.Fatal("ttsPlayer is not one per App")
	}
	if (&App{}).ttsPlayer() == a.ttsPlayer() {
		t.Fatal("two Apps share a player")
	}
	pl := a.ttsPlayer()
	pl.playID, pl.playStat = "msg-1", "playing"
	a.ttsStop(pl)
	if pl.playID != "" || pl.playStat != "" {
		t.Fatalf("stop left %q %q", pl.playID, pl.playStat)
	}
}
