//go:build darwin && slstreamlive

package herdr

// Run by hand on a Mac with Screen Recording allowed (go test -tags
// slstreamlive -run TestSlStreamCheckLive -v ./internal/herdr): every
// online display's stream held against its still.

import "testing"

func TestSlStreamCheckLive(t *testing.T) {
	if err := slLoadVD(); err != nil {
		t.Skip(err)
	}
	if err := slLoadSC(); err != nil {
		t.Fatal(err)
	}
	for _, id := range slOnline() {
		b := slVD.bounds(id)
		w, h := slSCSize(b.W, b.H)
		streamed, err := SlProbeDisplay(id, 0, 0, b.W, b.H, w, h)
		if err != nil {
			t.Logf("display %d: stream: %v", id, err)
			continue
		}
		still := slStill(id, w, h)
		t.Logf("display %d (%vx%v, main %v): differs by %d; shows itself %v", id, b.W, b.H, id == slVD.mainID(), slMeanDiff(streamed, still), slStreamShowsDisplay(id))
	}
}
