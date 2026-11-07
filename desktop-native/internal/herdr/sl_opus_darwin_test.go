//go:build darwin

package herdr

import (
	"math"
	"testing"
)

// TestSlOpusEncodes is the real AudioToolbox encoder: one second of a
// stereo tone comes out as ~50 stereo Opus packets.
func TestSlOpusEncodes(t *testing.T) {
	enc, err := SlNewOpus(SlOpusBitrate)
	if err != nil {
		t.Fatalf("no Opus encoder: %v", err)
	}
	defer enc.Close()
	var pkts [][]byte
	// 10 ms chunks, the size ScreenCaptureKit tends to deliver.
	for c := 0; c < 100; c++ {
		pcm := make([]float32, 480*2)
		for i := 0; i < 480; i++ {
			n := float64(c*480 + i)
			pcm[2*i] = float32(0.3 * math.Sin(2*math.Pi*440*n/48000))
			pcm[2*i+1] = float32(0.3 * math.Sin(2*math.Pi*660*n/48000))
		}
		p, err := enc.Encode(pcm)
		if err != nil {
			t.Fatal(err)
		}
		pkts = append(pkts, p...)
	}
	if len(pkts) == 0 {
		t.Fatal("no packets")
	}
	total := 0
	for _, p := range pkts {
		total += len(p)
		if len(p) < 2 {
			t.Fatalf("tiny packet %x", p)
		}
	}
	t.Logf("%d packets, %d bytes (%.0f kbit/s), last TOC %08b", len(pkts), total, float64(total)*8/1000, pkts[len(pkts)-1][0])
	if len(pkts) < 45 || len(pkts) > 51 {
		t.Fatalf("got %d packets for 1s, want ~50", len(pkts))
	}
	// TOC: bit 2 is the stereo flag; the config (top 5 bits) says 20 ms.
	last := pkts[len(pkts)-1][0]
	if last&0x04 == 0 {
		t.Errorf("last packet is mono (TOC %08b)", last)
	}
}
