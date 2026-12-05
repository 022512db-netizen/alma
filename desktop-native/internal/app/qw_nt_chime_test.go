package app

import (
	"math"
	"testing"
)

// The embedded chime is the shared file (design-assets/notification-chime):
// it decodes, and plays at the card's volume.
func TestQwNtChimeDecodes(t *testing.T) {
	pcm, rate := qwNtChimePCM(qwNtChimeWAV, qwNtChimeVolume)
	if rate != 48000 || len(pcm) < rate/4 || len(pcm) > rate {
		t.Fatalf("rate %d, %d samples", rate, len(pcm))
	}
	peak := 0.0
	for _, v := range pcm {
		peak = math.Max(peak, math.Abs(float64(v)))
	}
	if want := math.Pow(10, -1.0/20) * qwNtChimeVolume; math.Abs(peak-want) > 0.01 {
		t.Fatalf("peak %.3f, want %.3f", peak, want)
	}
	if pcm, _ := qwNtChimePCM([]byte("RIFF....WAVE"), 1); pcm != nil {
		t.Fatal("decoded a file without samples")
	}
}
