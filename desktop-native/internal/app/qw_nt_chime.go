package app

import (
	"math"
	"sync"

	"github.com/egoist/mygo/audio"
)

// The notification chime, components/notifications/chime.ts: a two-note
// "ting → ling" (A5, then E6 110ms later), each note a sine pair detuned
// ±4 cents plus an octave at low gain, every voice with a 6ms linear attack,
// an exponential decay to 0.0001 and a low-pass closing from freq×6 to
// freq×1.5. Web Audio renders it live; here it is rendered once to PCM and
// replayed.

const qwNtChimeRate = 48000

type qwNtVoice struct {
	freq, delay, decay, peak, detune float64
}

var qwNtChimeVoices = []qwNtVoice{
	{880, 0, 0.55, 1.0, -4},
	{880, 0, 0.55, 0.5, +4},
	{880 * 2, 0, 0.45, 0.18, 0},
	{1318.5, 0.11, 0.6, 1.0, -4},
	{1318.5, 0.11, 0.6, 0.5, +4},
	{1318.5 * 2, 0.11, 0.5, 0.18, 0},
}

var (
	qwNtChimeOnce  sync.Once
	qwNtChimeSound *audio.Sound
)

// qwNtChimePCM renders the chime at volume (playNotificationChime's 0.18).
func qwNtChimePCM(volume float64) []float32 {
	total := 0.0
	for _, v := range qwNtChimeVoices {
		total = max(total, v.delay+v.decay+0.05)
	}
	n := int(total * qwNtChimeRate)
	out := make([]float64, n)
	// Web Audio's lowpass Q is in dB.
	q := math.Pow(10, 0.7/20)
	for _, v := range qwNtChimeVoices {
		f := v.freq * math.Pow(2, v.detune/1200)
		start := int(v.delay * qwNtChimeRate)
		end := min(n, int((v.delay+v.decay+0.05)*qwNtChimeRate))
		var x1, x2, y1, y2 float64
		for i := start; i < end; i++ {
			t := float64(i-start) / qwNtChimeRate
			var g float64
			switch {
			case t < 0.006:
				g = v.peak * t / 0.006
			case t < v.decay:
				g = v.peak * math.Pow(0.0001/v.peak, (t-0.006)/(v.decay-0.006))
			default:
				g = 0.0001 // the ramp holds its last value until stop
			}
			x := math.Sin(2 * math.Pi * f * t)
			// RBJ low-pass, its cutoff on an exponential ramp.
			fc := v.freq * 6 * math.Pow(1.5/6, min(t/v.decay, 1))
			w0 := 2 * math.Pi * min(fc, qwNtChimeRate*0.45) / qwNtChimeRate
			alpha := math.Sin(w0) / (2 * q)
			cw := math.Cos(w0)
			a0 := 1 + alpha
			b0 := (1 - cw) / 2 / a0
			b1 := (1 - cw) / a0
			b2 := b0
			a1 := -2 * cw / a0
			a2 := (1 - alpha) / a0
			y := b0*x + b1*x1 + b2*x2 - a1*y1 - a2*y2
			x2, x1, y2, y1 = x1, x, y1, y
			out[i] += y * g
		}
	}
	pcm := make([]float32, n)
	for i, s := range out {
		pcm[i] = float32(math.Max(-1, math.Min(1, s*volume)))
	}
	return pcm
}

// qwNtPlayChime plays the chime; overlapping calls ring together, as the
// TSX lets earlier voices decay.
func qwNtPlayChime() {
	qwNtChimeOnce.Do(func() {
		qwNtChimeSound = audio.NewSound(qwNtChimeRate, 1, qwNtChimePCM(0.18))
	})
	if qwNtChimeSound != nil {
		qwNtChimeSound.Play()
	}
}
