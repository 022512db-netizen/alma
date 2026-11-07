package app

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
)

// The Appshots shutter: electron/services/appshotSound.ts. A short camera
// "chk" (filtered noise click, a bell of inharmonic partials, a low thump)
// synthesised once into <userData>/appshot-shutter-v2.wav and played with
// afplay, detached, the instant the double tap lands. macOS only.

const (
	asSoundRate = 44100
	asSoundDur  = 0.28
)

var (
	asSoundOnce sync.Once
	asSoundPath string
)

// asShutterWAV is synthesizeShutterWav: 44.1kHz mono 16-bit PCM.
func asShutterWAV() []byte {
	n := int(asSoundRate * asSoundDur)
	s := make([]float64, n)
	partials := []struct{ f, d, a float64 }{
		{880, 11, 0.34}, {1320.5, 17, 0.22}, {1761.2, 22, 0.16}, {2637.4, 30, 0.10}, {4434.1, 50, 0.05},
	}
	// Deterministic noise (the TS uses Math.random; any white noise does).
	seed := uint32(0x9e3779b9)
	rnd := func() float64 {
		seed ^= seed << 13
		seed ^= seed >> 17
		seed ^= seed << 5
		return float64(seed)/float64(math.MaxUint32)*2 - 1
	}
	prevIn, prevOut := 0.0, 0.0
	for i := range n {
		t := float64(i) / asSoundRate
		v := 0.0
		// Click: high-passed noise, 0.5ms attack, fast exp decay, first 10ms.
		if t < 0.010 {
			in := rnd()
			out := 0.92 * (prevOut + in - prevIn)
			prevIn, prevOut = in, out
			att := math.Min(1, t/0.0005)
			v += out * att * math.Exp(-260*t) * 0.55
		}
		// Bell, gated in over 1.5ms.
		gate := math.Min(1, t/0.0015)
		for _, p := range partials {
			v += math.Sin(2*math.Pi*p.f*t) * math.Exp(-p.d*t) * p.a * gate
		}
		// Thump.
		if t < 0.080 {
			v += math.Sin(2*math.Pi*220*t) * math.Exp(-35*t) * 0.08
		}
		s[i] = math.Tanh(0.9*v) * 0.85
	}
	fade := asSoundRate * 12 / 1000 // floor(SR * 0.012)
	for i := range fade {
		s[n-1-i] *= float64(i) / float64(fade)
	}
	var b bytes.Buffer
	data := n * 2
	b.WriteString("RIFF")
	binary.Write(&b, binary.LittleEndian, uint32(36+data))
	b.WriteString("WAVEfmt ")
	binary.Write(&b, binary.LittleEndian, uint32(16))
	binary.Write(&b, binary.LittleEndian, uint16(1))
	binary.Write(&b, binary.LittleEndian, uint16(1))
	binary.Write(&b, binary.LittleEndian, uint32(asSoundRate))
	binary.Write(&b, binary.LittleEndian, uint32(asSoundRate*2))
	binary.Write(&b, binary.LittleEndian, uint16(2))
	binary.Write(&b, binary.LittleEndian, uint16(16))
	b.WriteString("data")
	binary.Write(&b, binary.LittleEndian, uint32(data))
	for _, v := range s {
		v = math.Max(-1, math.Min(1, v*0.9))
		binary.Write(&b, binary.LittleEndian, int16(math.Round(v*32760)))
	}
	return b.Bytes()
}

// asPrewarmShutter writes the WAV once (prewarmShutterSound).
func asPrewarmShutter(dir string) string {
	asSoundOnce.Do(func() {
		if dir == "" {
			return
		}
		p := filepath.Join(dir, "appshot-shutter-v2.wav")
		if st, err := os.Stat(p); err == nil && st.Size() > 44 {
			asSoundPath = p
			return
		}
		_ = os.MkdirAll(dir, 0o755)
		if os.WriteFile(p, asShutterWAV(), 0o644) == nil {
			asSoundPath = p
		}
	})
	return asSoundPath
}

// asPlayShutter is playShutterNow: afplay at volume 0.7, not waited on.
func asPlayShutter(dir string) {
	if runtime.GOOS != "darwin" {
		return
	}
	p := asPrewarmShutter(dir)
	if p == "" {
		return
	}
	cmd := exec.Command("/usr/bin/afplay", "-v", "0.7", p)
	if cmd.Start() == nil {
		go cmd.Wait()
	}
}
