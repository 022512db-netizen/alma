//go:build e2e

package app

import (
	"bytes"
	"context"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// Speech input against the real GET /api/whisper/models: the microphone
// is a synthetic 440 Hz sine at gain 0.05 (the Electron reference's
// OscillatorNode), and Whisper a fake that checks the WAV it is given.
// The sandbox server's modelsDir gets a fake ggml-base.bin, which is
// what "downloaded" means to the server.

const spFakeModel = "alma-e2e fake whisper model\n"

// spSine is the synthetic source: 10 ms chunks in real time.
type spSine struct {
	stop chan struct{}
	once sync.Once
	done chan struct{}
}

func spStartSine(amp float64, onFrames func([]float32)) *spSine {
	s := &spSine{stop: make(chan struct{}), done: make(chan struct{})}
	go func() {
		defer close(s.done)
		buf := make([]float32, spRate/100)
		tick := time.NewTicker(10 * time.Millisecond)
		defer tick.Stop()
		n := 0
		for {
			select {
			case <-s.stop:
				return
			case <-tick.C:
			}
			for i := range buf {
				buf[i] = float32(amp * math.Sin(2*math.Pi*440*float64(n)/spRate))
				n++
			}
			onFrames(buf)
		}
	}()
	return s
}

func (s *spSine) Close() {
	s.once.Do(func() { close(s.stop) })
	<-s.done
}

// spFakeWhisper stands in for @fugood/whisper.node.
type spFakeWhisper struct {
	mu       sync.Mutex
	model    string
	wavs     [][]byte
	language string
	delay    time.Duration
	text     string
}

func (f *spFakeWhisper) Init(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if string(b) != spFakeModel {
		return os.ErrInvalid
	}
	f.mu.Lock()
	f.model = path
	f.mu.Unlock()
	time.Sleep(300 * time.Millisecond)
	return nil
}

func (f *spFakeWhisper) Transcribe(wav []byte, language string) (string, error) {
	f.mu.Lock()
	f.wavs = append(f.wavs, wav)
	f.language = language
	d, text := f.delay, f.text
	f.mu.Unlock()
	time.Sleep(d)
	return text, nil
}

func (f *spFakeWhisper) Close() {}

// spE2ESetup seeds the provider and speech settings, puts the fake model
// in the server's modelsDir (or takes it away), and swaps in the fakes.
func spE2ESetup(t *testing.T, downloaded bool, extra map[string]any) (string, *spFakeWhisper, *atomic.Int32) {
	t.Helper()
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	llm := fakeLLM(t)
	prov := map[string]any{
		"id": "fake", "name": "Fake", "type": "custom", "apiKey": "x", "baseURL": llm,
		"enabled": true, "models": []string{"fake-1"}, "apiFormat": "openai-chat",
	}
	cmpE2EPost(t, "POST", base+"/api/providers", prov, 400, 409, 500)
	cmpE2EPost(t, "PUT", base+"/api/providers/fake", prov)
	c := api.NewClient(base)
	settings := map[string]any{
		"chat":       map[string]any{"defaultModel": "fake:fake-1"},
		"onboarding": map[string]any{"dismissed": true, "permissionsDismissed": true},
		"whisper":    map[string]any{"enabled": true, "model": "base", "language": "auto"},
	}
	for k, v := range extra {
		settings[k] = v
	}
	if err := c.UpdateSettings(context.Background(), settings); err != nil {
		t.Fatal(err)
	}
	st, err := c.SpeechStatus(context.Background())
	if err != nil || st.ModelsDir == "" {
		t.Fatalf("whisper status: %v %+v", err, st)
	}
	model := spModelPath(st.ModelsDir, "base")
	if downloaded {
		if err := os.MkdirAll(filepath.Dir(model), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(model, []byte(spFakeModel), 0o644); err != nil {
			t.Fatal(err)
		}
	} else if b, err := os.ReadFile(model); err == nil && string(b) == spFakeModel {
		os.Remove(model) // only ever the fake this test wrote
	}

	fw := &spFakeWhisper{delay: 2500 * time.Millisecond, text: "hello from whisper"}
	var settingsOpened atomic.Int32
	oldSrc, oldTr, oldAccess, oldReq, oldOpen := spOpenSource, spNewTranscriber, spMicAccess, spRequestMic, spOpenMicSettings
	spOpenSource = func(onFrames func([]float32)) (spSource, error) { return spStartSine(0.05, onFrames), nil }
	spNewTranscriber = func(context.Context) spTranscriber { return fw }
	spMicAccess = func() string { return "granted" }
	spRequestMic = func(done func(bool)) { go done(true) }
	spOpenMicSettings = func() { settingsOpened.Add(1) }
	t.Cleanup(func() {
		spOpenSource, spNewTranscriber, spMicAccess, spRequestMic, spOpenMicSettings = oldSrc, oldTr, oldAccess, oldReq, oldOpen
	})
	return base, fw, &settingsOpened
}

func spE2EApp(t *testing.T, base string) (*App, *ui.Tester, *pump) {
	t.Helper()
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	a.Connect(base)
	t.Cleanup(a.Close)
	p.until(t, "connect + models", 20*time.Second, tt, func() bool {
		return a.connected && a.threadsReady && len(a.models) > 0 && a.defaultModel != "" && truthy(a.settingAt("whisper.enabled"))
	})
	tt.Move(600, 300)
	tt.Advance(500 * time.Millisecond)
	return a, tt, p
}

func spPause(t *testing.T, p *pump, tt *ui.Tester, d time.Duration) {
	end := time.Now().Add(d)
	p.until(t, "pause", d+5*time.Second, tt, func() bool { return time.Now().After(end) })
}

func spMic(t *testing.T, tt *ui.Tester) ui.Rect {
	t.Helper()
	r, ok := tt.Find("Voice Input")
	if !ok {
		t.Fatalf("no Voice Input action: %v", tt.Texts())
	}
	return r
}

// spCheckWAV checks a 16 kHz mono 16-bit WAV of about secs seconds whose
// level is the sine's.
func spCheckWAV(t *testing.T, wav []byte, secs float64) {
	t.Helper()
	if len(wav) < 44 || !bytes.Equal(wav[0:4], []byte("RIFF")) || !bytes.Equal(wav[8:16], []byte("WAVEfmt ")) {
		t.Fatalf("not a WAV: % x", wav[:min(44, len(wav))])
	}
	if ch, rate, bits := binary.LittleEndian.Uint16(wav[22:]), binary.LittleEndian.Uint32(wav[24:]), binary.LittleEndian.Uint16(wav[34:]); ch != 1 || rate != 16000 || bits != 16 {
		t.Fatalf("WAV format: %d ch, %d Hz, %d bits", ch, rate, bits)
	}
	n := int(binary.LittleEndian.Uint32(wav[40:])) / 2
	got := float64(n) / 16000
	if got < secs*0.6 || got > secs*1.6 {
		t.Fatalf("WAV is %.2fs, want about %.2fs", got, secs)
	}
	peak := 0
	for i := range n {
		v := int(int16(binary.LittleEndian.Uint16(wav[44+i*2:])))
		peak = max(peak, max(v, -v))
	}
	if want := 1638; peak < want*9/10 || peak > want*11/10 {
		t.Fatalf("WAV peak %d, want about %d", peak, want)
	}
}

// TestE2ESpeechFlow is speech.mjs's downloaded run: idle, hover tooltip,
// recording with the SoundWave, processing spinner, and the transcript
// appended to the draft, light and dark.
func TestE2ESpeechFlow(t *testing.T) {
	base, fw, _ := spE2ESetup(t, true, nil)
	a, tt, p := spE2EApp(t, base)
	wk, _ := a.palBinding("toggleWhisper")
	hint := " (" + kbLabel(wk) + ")"
	for _, scheme := range []string{"light", "dark"} {
		tt.SetDark(scheme == "dark")
		a.draft[a.current] = ""
		tt.Move(600, 300)
		tt.Advance(time.Second)
		shot(t, tt, scheme+"-sp-1-idle")
		r := spMic(t, tt)
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
		tt.Frame()
		tt.Advance(900 * time.Millisecond)
		if !tt.HasText("Click to start voice input" + hint) {
			t.Errorf("hover tooltip missing: %v", tt.Texts())
		}
		shot(t, tt, scheme+"-sp-2-hover")

		tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
		sawInit := false
		p.until(t, "recording", 10*time.Second, tt, func() bool {
			sawInit = sawInit || a.sp.phase == spInitializing
			return a.sp.phase == spRecording
		})
		if !sawInit {
			t.Errorf("never showed initializing")
		}
		started := time.Now()
		spPause(t, p, tt, 1200*time.Millisecond)
		tt.Advance(300 * time.Millisecond)
		if lv := a.spLevelNow(); lv < 0.5 {
			t.Errorf("level of the sine = %v, want the analyser's ~0.7+", lv)
		}
		shot(t, tt, scheme+"-sp-3-recording")
		if tt.HasText("Click to stop recording" + hint) {
			t.Errorf("tooltip still open after the press (Radix closes it)")
		}
		tt.Move(600, 300)
		tt.Advance(600 * time.Millisecond)
		r = spMic(t, tt)
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
		tt.Frame()
		tt.Advance(900 * time.Millisecond)
		if !tt.HasText("Click to stop recording" + hint) {
			t.Errorf("recording tooltip missing: %v", tt.Texts())
		}
		shot(t, tt, scheme+"-sp-3c-recording-hover")
		tt.Move(600, 300)
		tt.Advance(600 * time.Millisecond)
		shot(t, tt, scheme+"-sp-3b-recording-rest")

		r = spMic(t, tt)
		tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
		secs := time.Since(started).Seconds()
		if a.sp.phase != spProcessing {
			t.Fatalf("phase after stop = %d, want processing", a.sp.phase)
		}
		spPause(t, p, tt, 400*time.Millisecond)
		tt.Advance(400 * time.Millisecond)
		shot(t, tt, scheme+"-sp-4-processing")
		p.until(t, "transcript", 10*time.Second, tt, func() bool { return a.sp.phase == spIdle })
		if got := a.draft[a.current]; got != "hello from whisper" {
			t.Errorf("draft = %q", got)
		}
		fw.mu.Lock()
		wav, lang := fw.wavs[len(fw.wavs)-1], fw.language
		fw.mu.Unlock()
		spCheckWAV(t, wav, secs)
		if lang != "auto" {
			t.Errorf("language = %q", lang)
		}
		tt.Move(600, 300)
		tt.Advance(500 * time.Millisecond)
		shot(t, tt, scheme+"-sp-5-inserted")
	}
	// A second transcript is appended with a space.
	r := spMic(t, tt)
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	p.until(t, "recording 2", 10*time.Second, tt, func() bool { return a.sp.phase == spRecording })
	spPause(t, p, tt, 300*time.Millisecond)
	fw.mu.Lock()
	fw.delay, fw.text = 100*time.Millisecond, "again"
	fw.mu.Unlock()
	r = spMic(t, tt)
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	p.until(t, "transcript 2", 10*time.Second, tt, func() bool { return a.sp.phase == spIdle })
	if got := a.draft[a.current]; got != "hello from whisper again" {
		t.Errorf("appended draft = %q", got)
	}
}

// TestE2ESpeechErrors: the model missing on the server (speech.mjs's
// error run, with its hover), then the microphone denied (which opens
// the privacy settings) and not granted.
func TestE2ESpeechErrors(t *testing.T) {
	base, _, opened := spE2ESetup(t, false, nil)
	a, tt, p := spE2EApp(t, base)
	for _, scheme := range []string{"light", "dark"} {
		tt.SetDark(scheme == "dark")
		a.sp.err = ""
		tt.Advance(time.Second)
		r := spMic(t, tt)
		tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
		p.until(t, "model error", 10*time.Second, tt, func() bool { return a.sp.phase == spIdle && a.sp.err != "" })
		if !strings.HasPrefix(a.sp.err, "Speech model not downloaded") {
			t.Errorf("error = %q", a.sp.err)
		}
		tt.Move(600, 300)
		tt.Advance(500 * time.Millisecond)
		shot(t, tt, scheme+"-sp-6-error")
		// The home's suggestion pills load meanwhile and move the composer.
		r = spMic(t, tt)
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
		tt.Frame()
		tt.Advance(900 * time.Millisecond)
		if !tt.HasText("Speech model not downloaded. Go to Settings > Speech to download.") {
			t.Errorf("error tooltip missing: %v", tt.Texts())
		}
		shot(t, tt, scheme+"-sp-6b-error-hover")
		tt.Move(600, 300)
	}

	spMicAccess = func() string { return "denied" }
	r := spMic(t, tt)
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	p.until(t, "denied", 10*time.Second, tt, func() bool { return strings.HasPrefix(a.sp.err, "Microphone access denied") })
	p.until(t, "privacy settings", 5*time.Second, tt, func() bool { return opened.Load() == 1 })
	tt.Advance(500 * time.Millisecond)
	shot(t, tt, "light-sp-7-denied")

	spMicAccess = func() string { return "not-determined" }
	spRequestMic = func(done func(bool)) { go done(false) }
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	p.until(t, "not granted", 10*time.Second, tt, func() bool {
		return a.sp.err == "Microphone permission is required for voice input."
	})
	if opened.Load() != 1 {
		t.Errorf("privacy settings opened %d times, want once (only when denied)", opened.Load())
	}
}

// TestE2ESpeechShortcut: keybindings.toggleWhisper starts and stops, and
// does nothing while speech input is off; turning it off mid-recording
// drops the recording.
func TestE2ESpeechShortcut(t *testing.T) {
	base, fw, _ := spE2ESetup(t, true, nil)
	fw.delay = 100 * time.Millisecond
	a, tt, p := spE2EApp(t, base)
	tt.Key(ui.Super|ui.Shift, ui.KeyV)
	p.until(t, "recording by shortcut", 10*time.Second, tt, func() bool { return a.sp.phase == spRecording })
	spPause(t, p, tt, 300*time.Millisecond)
	tt.Key(ui.Super|ui.Shift, ui.KeyV)
	p.until(t, "transcript by shortcut", 10*time.Second, tt, func() bool {
		return a.sp.phase == spIdle && a.draft[a.current] == "hello from whisper"
	})

	// Off mid-recording: the action goes and the recording is dropped.
	tt.Key(ui.Super|ui.Shift, ui.KeyV)
	p.until(t, "recording again", 10*time.Second, tt, func() bool { return a.sp.phase == spRecording })
	c := api.NewClient(base)
	if err := c.UpdateSettings(context.Background(), map[string]any{"whisper": map[string]any{"enabled": false}}); err != nil {
		t.Fatal(err)
	}
	p.until(t, "speech off", 10*time.Second, tt, func() bool { return !truthy(a.settingAt("whisper.enabled")) })
	tt.Frame()
	if a.sp.phase != spIdle || a.sp.src != nil {
		t.Errorf("still recording with speech input off: phase %d", a.sp.phase)
	}
	if _, ok := tt.Find("Voice Input"); ok {
		t.Errorf("Voice Input shown while off")
	}
	tt.Key(ui.Super|ui.Shift, ui.KeyV)
	tt.Frame()
	if a.sp.phase != spIdle || a.sp.pending {
		t.Errorf("shortcut started speech input while off")
	}
}
