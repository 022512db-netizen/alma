package audio

import (
	"math"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestVoiceProcessingEcho measures echo cancellation on the machine's
// real devices: it plays a far-end recording through the output while
// recording, once plain and once with VoiceProcessing, and compares how
// much of it each recording holds once the canceller converged (ERLE).
// MYGO_AEC_NEAR, a command, plays a near-end sound some other way
// afterwards, which the canceller must keep. It needs a microphone that
// hears the speakers (or a loopback), so it runs only with MYGO_AEC_TEST
// set; MYGO_AEC_FAR names a WAV to play.
func TestVoiceProcessingEcho(t *testing.T) {
	if os.Getenv("MYGO_AEC_TEST") == "" {
		t.Skip("set MYGO_AEC_TEST to measure echo cancellation on this machine's devices")
	}
	far := voiceTestFar(t)
	const rate = 48000
	type take struct {
		far, near []float32
		proc      Processing
	}
	record := func(voice bool) take {
		var mu sync.Mutex
		var rec []float32
		in, err := OpenInput(InputOptions{SampleRate: rate, VoiceProcessing: voice}, func(s []float32) {
			mu.Lock()
			rec = append(rec, s...)
			mu.Unlock()
		})
		if err != nil {
			t.Fatalf("OpenInput(voice=%v): %v", voice, err)
		}
		at := func() int { mu.Lock(); defer mu.Unlock(); return len(rec) }
		time.Sleep(1500 * time.Millisecond)
		start := at()
		NewSound(rate, 1, far).Play()
		time.Sleep(time.Duration(len(far))*time.Second/rate + 400*time.Millisecond)
		mid := at()
		if cmd := os.Getenv("MYGO_AEC_NEAR"); cmd != "" {
			if out, err := exec.Command("sh", "-c", cmd).CombinedOutput(); err != nil {
				t.Fatalf("near-end command: %v\n%s", err, out)
			}
			time.Sleep(300 * time.Millisecond)
		}
		end := at()
		in.Close()
		mu.Lock()
		defer mu.Unlock()
		t.Logf("voice=%v: processing %+v (err %v), %d samples", voice, in.Processing(), VoiceProcessingError(), len(rec))
		return take{far: rec[start:mid], near: rec[mid:end], proc: in.Processing()}
	}
	plain := record(false)
	time.Sleep(500 * time.Millisecond)
	voice := record(true)
	// The canceller converges within the first second and a half.
	skip := rate * 3 / 2
	tail := func(s []float32) []float32 {
		if len(s) <= skip {
			return nil
		}
		return s[skip:]
	}
	db := func(a, b []float32) float64 { return 10 * math.Log10(voiceEnergy(a)/voiceEnergy(b)) }
	t.Logf("far end: plain %.1f dBFS, voice %.1f dBFS", voiceDBFS(tail(plain.far)), voiceDBFS(tail(voice.far)))
	erle := db(tail(plain.far), tail(voice.far))
	t.Logf("echo suppression (ERLE) after convergence: %.1f dB; over the whole far end: %.1f dB", erle, db(plain.far, voice.far))
	if len(plain.near) > 0 {
		t.Logf("near end: plain %.1f dBFS, voice %.1f dBFS (kept: %.1f dB)", voiceDBFS(plain.near), voiceDBFS(voice.near), -db(plain.near, voice.near))
	}
	if !voice.proc.EchoCancellation {
		t.Fatalf("no echo cancellation here: %v", VoiceProcessingError())
	}
	if erle < 15 {
		t.Errorf("echo suppression %.1f dB, want at least 15", erle)
	}
}

func voiceTestFar(t *testing.T) []float32 {
	if p := os.Getenv("MYGO_AEC_FAR"); p != "" {
		f, err := os.Open(p)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		d, _, err := NewDecoder(f)
		if err != nil {
			t.Fatal(err)
		}
		s, err := ReadSound(d)
		if err != nil {
			t.Fatal(err)
		}
		if s.rate != 48000 || s.channels != 1 {
			t.Fatalf("%s: want mono 48 kHz, got %d ch at %d", p, s.channels, s.rate)
		}
		return s.samples
	}
	// Speech-like: a vowel's harmonics, syllable-modulated, 6 s.
	out := make([]float32, 48000*6)
	for i := range out {
		x := float64(i) / 48000
		f0 := 140 + 30*math.Sin(2*math.Pi*0.7*x)
		env := math.Max(0, math.Sin(2*math.Pi*3.3*x))
		var v float64
		for h := 1; h <= 12; h++ {
			v += math.Sin(2*math.Pi*f0*float64(h)*x) / float64(h)
		}
		out[i] = float32(0.25 * env * v)
	}
	return out
}

func voiceEnergy(s []float32) float64 {
	var e float64
	for _, v := range s {
		e += float64(v) * float64(v)
	}
	return e/float64(max(1, len(s))) + 1e-12
}

func voiceDBFS(s []float32) float64 { return 10 * math.Log10(voiceEnergy(s)) }

// TestVoiceProcessingProbe opens an input with VoiceProcessing and says
// what the machine gave, for machines without a microphone that hears
// the speakers. It runs only with MYGO_AEC_PROBE set.
func TestVoiceProcessingProbe(t *testing.T) {
	if os.Getenv("MYGO_AEC_PROBE") == "" {
		t.Skip("set MYGO_AEC_PROBE to see what voice processing this machine gives")
	}
	var n atomic.Int64
	in, err := OpenInput(InputOptions{SampleRate: 48000, VoiceProcessing: true}, func(s []float32) { n.Add(int64(len(s))) })
	if err != nil {
		t.Logf("OpenInput: %v (voice processing: %v)", err, VoiceProcessingError())
		return
	}
	time.Sleep(time.Second)
	in.Close()
	t.Logf("processing %+v (err %v), %d samples in a second", in.Processing(), VoiceProcessingError(), n.Load())
}
