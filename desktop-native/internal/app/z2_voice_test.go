package app

import (
	"math"
	"testing"

	"github.com/egoist/mygo/audio"
)

// The stages the OS's voice processing did aren't done again.
func TestZ2VoiceProcSkipsOSStages(t *testing.T) {
	// Quiet speech-like bursts, 200 ms on and off, over faint noise.
	quiet := make([]float32, 3*48000)
	seed := uint32(1)
	for i := range quiet {
		seed = seed*1664525 + 1013904223
		v := 1e-4 * (float64(seed>>8)/(1<<24) - 0.5)
		if (i/9600)%2 == 0 {
			v += 0.01 * math.Sin(2*math.Pi*300*float64(i)/48000)
		}
		quiet[i] = float32(v)
	}
	// The last burst: 2.8 s to 3 s is off, 2.4 s to 2.6 s on.
	burst := func(s []float32) []float32 { return s[48000*24/10 : 48000*26/10] }
	rms := func(s []float32) float64 {
		var e float64
		for _, v := range s {
			e += float64(v) * float64(v)
		}
		return math.Sqrt(e / float64(len(s)))
	}
	run := func(proc audio.Processing) float64 {
		p := x1NewVoiceProc(48000)
		p.osDid(proc)
		var out []float32
		for at := 0; at < len(quiet); at += 480 {
			out = append(out, p.process(quiet[at:at+480])...)
		}
		return rms(burst(out))
	}
	in := rms(burst(quiet))
	if got := run(audio.Processing{}); got < in*2 {
		t.Errorf("plain input: %.4f, want the AGC to raise %.4f", got, in)
	}
	if got := run(audio.Processing{EchoCancellation: true, NoiseSuppression: true, AutoGainControl: true}); math.Abs(got-in) > 1e-7 {
		t.Errorf("OS did all: %.6f, want the input's %.6f untouched", got, in)
	}
	if got := run(audio.Processing{EchoCancellation: true, AutoGainControl: true}); got > in*1.01 {
		t.Errorf("OS did AGC: %.4f, want no gain over %.4f", got, in)
	}
	if got := run(audio.Processing{EchoCancellation: true, NoiseSuppression: true}); got < in*2 {
		t.Errorf("OS did NS only: %.4f, want the AGC here to raise %.4f", got, in)
	}
}
