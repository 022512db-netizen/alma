package app

// Speech input's microphone as getUserMedia gives it to SpeechInputAction:
// Chromium's audio constraints default echoCancellation, noiseSuppression
// and autoGainControl to true, so the stream the analyser and the
// MediaRecorder read has been through WebRTC's audio processing. mygo's
// audio.OpenInput hands over the raw input (an Audio Queue, WASAPI shared
// mode, PulseAudio), so the same three stages run here, on the input's
// thread, before the level and the recording see the samples:
//
//   - a high-pass filter at 80 Hz (APM's, before the rest), taking out
//     rumble and DC;
//   - noise suppression: a downward expander under a tracked noise floor,
//     up to 18 dB down, in place of WebRTC's spectral suppressor;
//   - automatic gain control: speech brought towards -20 dBFS RMS, by at
//     most +24 dB and never down, changing at most 6 dB a second, then a
//     soft limiter, as AGC2's adaptive digital gain and limiter do.
//
// Echo cancellation takes the app's own playback out of the microphone,
// as Chromium cancels audio Chromium itself plays: the input opens with
// mygo's VoiceProcessing (macOS VoiceProcessingIO, a Windows
// communications stream's effects or the Voice Capture DSP, a PulseAudio
// or PipeWire echo-cancel source), which does it in the OS and routes the
// app's sounds through it while recording. What the OS path also did
// (audio.Processing) isn't done twice: with its noise suppression the
// high-pass filter and the expander here are left out, and with its gain
// control the AGC and limiter here. Without voice processing on the
// machine, the input is a plain one and all three stages run.

import (
	"math"
	"sync/atomic"

	"github.com/egoist/mygo/audio"
)

func init() {
	raw := spOpenSource
	spOpenSource = func(onFrames func([]float32)) (spSource, error) {
		pr := x1NewVoiceProc(spRate)
		src, err := raw(func(s []float32) { onFrames(pr.process(s)) })
		if v, ok := src.(interface{ Processing() audio.Processing }); ok && err == nil {
			pr.osDid(v.Processing())
		}
		return src, err
	}
}

type x1VoiceProc struct {
	rate float64
	// high-pass biquad
	b0, b1, b2, a1, a2 float64
	x1, x2, y1, y2     float64
	// noise floor and speech level (RMS, linear)
	floor, speech float64
	frames        int
	gate, gain    float64
	out           []float32
	// what the OS's voice processing did already, set once it opened
	osNS, osAGC atomic.Bool
}

// osDid leaves out the stages the input's voice processing did.
func (p *x1VoiceProc) osDid(proc audio.Processing) {
	p.osNS.Store(proc.NoiseSuppression)
	p.osAGC.Store(proc.AutoGainControl)
}

func x1NewVoiceProc(rate int) *x1VoiceProc {
	p := &x1VoiceProc{rate: float64(rate), gate: 1, gain: 1, floor: 1e-3, speech: 0.1}
	// RBJ high-pass, Q = 1/√2.
	w := 2 * math.Pi * 80 / p.rate
	cw, sw := math.Cos(w), math.Sin(w)
	alpha := sw / (2 * (math.Sqrt2 / 2)) // sin(w)/(2Q), Q = √2/2
	a0 := 1 + alpha
	p.b0 = (1 + cw) / 2 / a0
	p.b1 = -(1 + cw) / a0
	p.b2 = (1 + cw) / 2 / a0
	p.a1 = -2 * cw / a0
	p.a2 = (1 - alpha) / a0
	return p
}

// process runs one buffer through the stages; the slice it returns is
// the processor's, valid until the next call.
func (p *x1VoiceProc) process(in []float32) []float32 {
	if cap(p.out) < len(in) {
		p.out = make([]float32, len(in))
	}
	out := p.out[:len(in)]
	const block = 480 // 10 ms at 48 kHz
	for at := 0; at < len(in); at += block {
		end := min(at+block, len(in))
		p.block(in[at:end], out[at:end])
	}
	return out
}

func (p *x1VoiceProc) block(in, out []float32) {
	n := float64(len(in))
	if n == 0 {
		return
	}
	dt := n / p.rate
	osNS, osAGC := p.osNS.Load(), p.osAGC.Load()
	if osNS && osAGC {
		copy(out, in)
		return
	}
	var sum float64
	for i, s := range in {
		if osNS {
			out[i] = s
			sum += float64(s) * float64(s)
			continue
		}
		x := float64(s)
		y := p.b0*x + p.b1*p.x1 + p.b2*p.x2 - p.a1*p.y1 - p.a2*p.y2
		p.x2, p.x1, p.y2, p.y1 = p.x1, x, p.y1, y
		out[i] = float32(y)
		sum += y * y
	}
	rms := math.Sqrt(sum / n)
	p.frames++
	// The noise floor follows quiet blocks down at once and rises slowly
	// (3 dB a second), as a minimum-statistics tracker does.
	if rms < p.floor || p.frames < 10 {
		p.floor = max(rms, 1e-5)
	} else {
		p.floor *= math.Pow(10, 3.0/20*dt)
	}
	// Noise suppression: below twice the floor, expanded down 2:1, at
	// most 18 dB; fast to open, slower to close.
	target := 1.0
	if th := p.floor * 2; rms < th && !osNS {
		target = max(rms/th, math.Pow(10, -18.0/20))
	}
	if target > p.gate {
		p.gate += (target - p.gate) * min(1, dt/0.005)
	} else {
		p.gate += (target - p.gate) * min(1, dt/0.08)
	}
	// AGC: the speech level is tracked over blocks well above the floor.
	if rms > p.floor*4 && rms > 1e-4 {
		p.speech += (rms - p.speech) * min(1, dt/0.4)
	}
	want := min(max(math.Pow(10, -20.0/20)/max(p.speech, 1e-6), 1), math.Pow(10, 24.0/20))
	step := math.Pow(10, 6.0/20*dt)
	p.gain = min(max(want, p.gain/step), p.gain*step)
	g := p.gate * p.gain
	if osAGC {
		g = p.gate
	}
	for i, s := range out {
		y := float64(s) * g
		if a := math.Abs(y); a > 0.9 { // soft limiter above -1 dBFS
			y = math.Copysign(0.9+0.1*math.Tanh((a-0.9)/0.1), y)
		}
		out[i] = float32(y)
	}
}
