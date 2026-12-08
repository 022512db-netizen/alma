//go:build darwin

package app

import (
	"testing"
	"time"
)

// slpProbePicture draws the probe as the capture reads it back: side×side
// BGRA, each cell's colour plus d, its edges blurred toward black.
func slpProbePicture(d int, blurEdges bool) []byte {
	const side = slpProbeSide
	px := make([]byte, side*side*4)
	for y := range side {
		for x := range side {
			col := slpProbeColor(x/slpProbeCell, y/slpProbeCell)
			i := (y*side + x) * 4
			edge := x%slpProbeCell == 0 || y%slpProbeCell == 0 || x%slpProbeCell == slpProbeCell-1 || y%slpProbeCell == slpProbeCell-1
			for k, c := range []byte{col[2], col[1], col[0]} {
				v := int(c) + d
				if blurEdges && edge {
					v /= 2
				}
				px[i+k] = byte(min(max(v, 0), 255))
			}
			px[i+3] = 255
		}
	}
	return px
}

func TestSlpProbeMatch(t *testing.T) {
	if !slpMatchesProbe(slpProbePicture(0, false)) {
		t.Fatal("the pattern itself isn't matched")
	}
	if !slpMatchesProbe(slpProbePicture(slpProbeSlack, true)) {
		t.Fatal("the pattern, a little off and blurred at the cells' edges, isn't matched")
	}
	if slpMatchesProbe(slpProbePicture(slpProbeSlack+4, false)) {
		t.Fatal("a picture off by more than the slack is matched")
	}
	black := make([]byte, slpProbeSide*slpProbeSide*4)
	if slpMatchesProbe(black) {
		t.Fatal("black is matched")
	}
	if slpMatchesProbe(black[:10]) {
		t.Fatal("a short picture is matched")
	}
	// The checkerboard averaged away (a capture that scaled it down).
	flat := make([]byte, len(black))
	for i := 0; i < len(flat); i += 4 {
		flat[i], flat[i+1], flat[i+2] = 8, 8, 8
	}
	if slpMatchesProbe(flat) {
		t.Fatal("the pattern averaged to one grey is matched")
	}
}

func TestSlpEase(t *testing.T) {
	if slpEase(0) != 0 || slpEase(1) != 1 || slpEase(2) != 1 || slpEase(-1) != 0 {
		t.Fatal("the ease doesn't run 0 to 1")
	}
	if slpEase(0.25) < 0.7 {
		t.Fatalf("not a strong ease-out: %.2f at a quarter", slpEase(0.25))
	}
}

func TestSlpShouldRetryUnlock(t *testing.T) {
	if !slpShouldRetryUnlock(false, false, 0) {
		t.Fatal("transient error right after unlock should retry")
	}
	if !slpShouldRetryUnlock(false, false, slpUnlockGrace-time.Millisecond) {
		t.Fatal("transient error inside grace window should retry")
	}
	if slpShouldRetryUnlock(false, false, slpUnlockGrace) {
		t.Fatal("error at grace deadline should stop retrying")
	}
	if slpShouldRetryUnlock(true, false, 0) {
		t.Fatal("probe match must never be retried")
	}
	if slpShouldRetryUnlock(true, true, 0) {
		t.Fatal("probe match must never be retried even if locked")
	}
	if !slpShouldRetryUnlock(false, true, slpUnlockGrace*2) {
		t.Fatal("re-locked session should wait instead of dismissing")
	}
}

func TestSlpSameScreens(t *testing.T) {
	a := []slpScreen{{display: 1, frame: slpRect{0, 0, 1440, 900}}}
	b := []slpScreen{{display: 1, frame: slpRect{0, 0, 1440, 900}}}
	if !slpSameScreens(a, b) {
		t.Fatal("identical screens not matched")
	}
	if slpSameScreens(a, []slpScreen{{display: 1, frame: slpRect{0, 0, 1920, 1080}}}) {
		t.Fatal("resized screen matched")
	}
	if slpSameScreens(a, append(b, slpScreen{display: 2, frame: slpRect{1440, 0, 1920, 1080}})) {
		t.Fatal("extra screen matched")
	}
}
