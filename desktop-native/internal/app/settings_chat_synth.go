package app

import (
	"encoding/binary"
	"log"
	"math"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/egoist/mygo"
)

// chatSynthManager's Preview: five random notes of the preset 120ms
// apart. Tone.js has no counterpart here, so the chain (PolySynth ->
// Filter -> Tremolo -> Reverb) is rendered to a WAV and handed to the
// platform's player.

type chatSynthPreset struct {
	wave                string
	a, d, sustain, r    float64
	cutoff              float64
	poles               int // rolloff -12 is one biquad, -24 two
	tremF, tremDepth    float64
	reverbDecay, revWet float64
}

var chatSynthTable = map[string]chatSynthPreset{
	"classic":  {"triangle", 0.01, 0.2, 0.2, 0.3, 2000, 1, 0.8, 0.3, 1.5, 0.7},
	"ethereal": {"sine", 0.1, 0.4, 0.4, 0.8, 3000, 2, 0.5, 0.5, 2.5, 0.8},
	"digital":  {"square", 0.005, 0.1, 0.1, 0.1, 4000, 1, 1.2, 0.2, 0.8, 0.3},
	"retro":    {"sawtooth", 0.02, 0.3, 0.3, 0.4, 1500, 2, 0.6, 0.4, 1.2, 0.5},
}

// chatSynthNotes is the manager's scale (C4 D4 F4 G4 A4 C5 D5).
var chatSynthNotes = []float64{261.63, 293.66, 349.23, 392.00, 440.00, 523.25, 587.33}

const chatSynthRate = 44100

// chatPlayDemo renders and plays the demo; headless it does nothing.
func chatPlayDemo(preset string, volume float64) {
	if !mygo.App.IsReady() {
		return
	}
	if z2SynthDemo(preset, volume) {
		return
	}
	go func() {
		pcm := chatSynthRender(preset, volume, rand.Intn)
		path := filepath.Join(os.TempDir(), "alma-synth-preview.wav")
		if err := os.WriteFile(path, chatSynthWAV(pcm), 0o600); err != nil {
			log.Printf("synth preview: %v", err)
			return
		}
		var cmds [][]string
		switch runtime.GOOS {
		case "darwin":
			cmds = [][]string{{"afplay", path}}
		case "windows":
			cmds = [][]string{{"powershell", "-NoProfile", "-Command", "(New-Object Media.SoundPlayer '" + path + "').PlaySync()"}}
		default:
			cmds = [][]string{{"paplay", path}, {"aplay", "-q", path}}
		}
		for _, c := range cmds {
			cmd := exec.Command(c[0], c[1:]...)
			gd1HideConsole(cmd) // powershell on Windows: no window for the preview
			if err := cmd.Run(); err == nil {
				return
			}
		}
	}()
}

// chatSynthRender renders the five-note demo as mono samples in [-1, 1].
func chatSynthRender(preset string, volume float64, pick func(int) int) []float64 {
	ps, ok := chatSynthTable[preset]
	if !ok {
		ps = chatSynthTable["classic"]
	}
	const gate = 0.0625 // '32n' at 120 bpm
	const step = 0.12
	total := 4*step + gate + ps.r + ps.reverbDecay
	n := int(total * chatSynthRate)
	dry := make([]float64, n)
	for i := 0; i < 5; i++ {
		chatSynthVoice(dry, int(float64(i)*step*chatSynthRate), chatSynthNotes[pick(len(chatSynthNotes))], gate, ps)
	}
	for k := 0; k < ps.poles; k++ {
		chatSynthLowpass(dry, ps.cutoff)
	}
	for i := range dry {
		t := float64(i) / chatSynthRate
		lfo := 0.5 + 0.5*math.Sin(2*math.Pi*ps.tremF*t)
		dry[i] *= 1 - ps.tremDepth*lfo
	}
	wet := chatSynthReverb(dry, ps.reverbDecay)
	// Volume: -6 dB + 20·log10(volume), as setVolume maps it.
	gain := 0.0
	if volume > 0 {
		gain = math.Pow(10, (-6+20*math.Log10(volume))/20)
	}
	out := make([]float64, n)
	for i := range out {
		v := ((1-ps.revWet)*dry[i] + ps.revWet*wet[i]) * gain * 0.5
		out[i] = math.Max(-1, math.Min(1, v))
	}
	return out
}

// chatSynthVoice adds one ADSR note at start.
func chatSynthVoice(buf []float64, start int, freq, gate float64, ps chatSynthPreset) {
	length := int((gate + ps.r) * chatSynthRate)
	for j := 0; j < length && start+j < len(buf); j++ {
		t := float64(j) / chatSynthRate
		buf[start+j] += chatSynthOsc(ps.wave, freq*t) * chatSynthEnv(t, gate, ps)
	}
}

func chatSynthEnv(t, gate float64, ps chatSynthPreset) float64 {
	level := func(t float64) float64 {
		switch {
		case t < ps.a:
			return t / ps.a
		case t < ps.a+ps.d:
			return 1 - (1-ps.sustain)*(t-ps.a)/ps.d
		}
		return ps.sustain
	}
	if t < gate {
		return level(t)
	}
	off := level(gate)
	return off * math.Exp(-5*(t-gate)/ps.r)
}

func chatSynthOsc(wave string, phase float64) float64 {
	x := phase - math.Floor(phase)
	switch wave {
	case "triangle":
		return 1 - 4*math.Abs(x-0.5)
	case "square":
		if x < 0.5 {
			return 1
		}
		return -1
	case "sawtooth":
		return 2*x - 1
	}
	return math.Sin(2 * math.Pi * x)
}

// chatSynthLowpass is one RBJ biquad lowpass (Q = 1, Tone's default).
func chatSynthLowpass(buf []float64, cutoff float64) {
	w := 2 * math.Pi * cutoff / chatSynthRate
	alpha := math.Sin(w) / 2
	cw := math.Cos(w)
	a0 := 1 + alpha
	b0, b1, b2 := (1-cw)/2/a0, (1-cw)/a0, (1-cw)/2/a0
	a1, a2 := -2*cw/a0, (1-alpha)/a0
	var x1, x2, y1, y2 float64
	for i, x := range buf {
		y := b0*x + b1*x1 + b2*x2 - a1*y1 - a2*y2
		x2, x1, y2, y1 = x1, x, y1, y
		buf[i] = y
	}
}

// chatSynthReverb is a Schroeder reverb (four combs, two allpasses)
// whose combs decay by 60 dB over decay seconds.
func chatSynthReverb(in []float64, decay float64) []float64 {
	out := make([]float64, len(in))
	for _, ms := range []float64{29.7, 37.1, 41.1, 43.7} {
		d := int(ms / 1000 * chatSynthRate)
		g := math.Pow(10, -3*ms/1000/decay)
		line := make([]float64, d)
		for i, x := range in {
			y := line[i%d]
			line[i%d] = x + g*y
			out[i] += y / 4
		}
	}
	for _, ms := range []float64{5.0, 1.7} {
		d := int(ms / 1000 * chatSynthRate)
		line := make([]float64, d)
		const g = 0.7
		for i, x := range out {
			buf := line[i%d]
			y := -g*x + buf
			line[i%d] = x + g*y
			out[i] = y
		}
	}
	return out
}

// chatSynthWAV encodes mono samples as 16-bit PCM.
func chatSynthWAV(pcm []float64) []byte {
	data := len(pcm) * 2
	b := make([]byte, 44+data)
	copy(b, "RIFF")
	binary.LittleEndian.PutUint32(b[4:], uint32(36+data))
	copy(b[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:], 16)
	binary.LittleEndian.PutUint16(b[20:], 1)
	binary.LittleEndian.PutUint16(b[22:], 1)
	binary.LittleEndian.PutUint32(b[24:], chatSynthRate)
	binary.LittleEndian.PutUint32(b[28:], chatSynthRate*2)
	binary.LittleEndian.PutUint16(b[32:], 2)
	binary.LittleEndian.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	binary.LittleEndian.PutUint32(b[40:], uint32(data))
	for i, v := range pcm {
		binary.LittleEndian.PutUint16(b[44+2*i:], uint16(int16(v*32767)))
	}
	return b
}
