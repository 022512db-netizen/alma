//go:build e2e

package app

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/audio"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// Speech input end to end with the real Whisper: a spoken sentence (macOS
// `say`, converted to 48 kHz mono) is the microphone, delivered in real
// time in 10 ms chunks through the voice processing the real input gets
// (x1_speech.go), recorded by SpeechInputAction's flow, transcribed by
// @fugood/whisper.node with the base model, and must land in the
// composer.

const z2WhisperPhrase = "The quick brown fox jumps over the lazy dog."

// z2SpeechWAV makes the spoken phrase and decodes it to 48 kHz mono.
func z2SpeechWAV(t *testing.T) []float32 {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("the spoken WAV is made with macOS say")
	}
	dir := t.TempDir()
	aiff, wav := filepath.Join(dir, "x.aiff"), filepath.Join(dir, "x.wav")
	if out, err := exec.Command("say", "-o", aiff, z2WhisperPhrase).CombinedOutput(); err != nil {
		t.Skipf("say: %v %s", err, out)
	}
	if out, err := exec.Command("afconvert", "-f", "WAVE", "-d", "LEI16@48000", "-c", "1", aiff, wav).CombinedOutput(); err != nil {
		t.Fatalf("afconvert: %v %s", err, out)
	}
	b, err := os.ReadFile(wav)
	if err != nil {
		t.Fatal(err)
	}
	d, _, err := audio.NewDecoder(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if d.SampleRate() != spRate || d.Channels() != 1 {
		t.Fatalf("WAV is %d Hz × %d, want %d mono", d.SampleRate(), d.Channels(), spRate)
	}
	var pcm []float32
	buf := make([]float32, 4096)
	for {
		n, err := d.Read(buf)
		pcm = append(pcm, buf[:n]...)
		if err == io.EOF || n == 0 {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	return pcm
}

// z2SpeechSource is the microphone: 300 ms of silence, the phrase, then
// silence until closed, 10 ms at a time in real time, each chunk through
// the input's voice processing.
type z2SpeechSource struct {
	stop, done chan struct{}
	once       sync.Once
}

func z2StartSpeech(pcm []float32, onFrames func([]float32)) *z2SpeechSource {
	s := &z2SpeechSource{stop: make(chan struct{}), done: make(chan struct{})}
	pr := x1NewVoiceProc(spRate)
	lead := spRate * 3 / 10
	go func() {
		defer close(s.done)
		chunk := make([]float32, spRate/100)
		tick := time.NewTicker(10 * time.Millisecond)
		defer tick.Stop()
		at := -lead
		for {
			select {
			case <-s.stop:
				return
			case <-tick.C:
			}
			for i := range chunk {
				j := at + i
				if j >= 0 && j < len(pcm) {
					chunk[i] = pcm[j]
				} else {
					chunk[i] = 0
				}
			}
			at += len(chunk)
			onFrames(pr.process(chunk))
		}
	}()
	return s
}

func (s *z2SpeechSource) Close() {
	s.once.Do(func() { close(s.stop) })
	<-s.done
}

// z2WhisperModel puts ggml-<id>.bin in the server's modelsDir: from
// ~/.cache/alma-e2e when it is there, else by the server's own download
// (which then fills the cache).
func z2WhisperModel(t *testing.T, base, id string) {
	t.Helper()
	ctx := context.Background()
	c := api.NewClient(base)
	st, err := c.SpeechStatus(ctx)
	if err != nil || st.ModelsDir == "" {
		t.Fatalf("whisper status: %v %+v", err, st)
	}
	dst := spModelPath(st.ModelsDir, id)
	home, _ := os.UserHomeDir()
	cache := filepath.Join(home, ".cache", "alma-e2e", filepath.Base(dst))
	if fi, err := os.Stat(cache); err == nil && fi.Size() > 1<<20 {
		if err := os.MkdirAll(st.ModelsDir, 0o755); err != nil {
			t.Fatal(err)
		}
		os.Remove(dst)
		if err := os.Symlink(cache, dst); err != nil {
			t.Fatal(err)
		}
		t.Logf("model %s from %s", id, cache)
	} else {
		t.Logf("downloading model %s through the server", id)
		if err := c.WhisperDownloadModel(ctx, id); err != nil {
			t.Fatalf("download %s: %v", id, err)
		}
		deadline := time.Now().Add(15 * time.Minute)
		for {
			m, err := c.WhisperModels(ctx)
			if err == nil && slices.Contains(m.DownloadedModels, id) {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("model %s not downloaded: %+v %v", id, m, err)
			}
			time.Sleep(time.Second)
		}
		if b, err := os.ReadFile(dst); err == nil && os.MkdirAll(filepath.Dir(cache), 0o755) == nil {
			_ = os.WriteFile(cache, b, 0o644)
		}
	}
	st, err = c.SpeechStatus(ctx)
	if err != nil || !slices.Contains(st.DownloadedModels, id) {
		t.Fatalf("server does not list %s: %+v %v", id, st, err)
	}
}

// z2WhisperModule points the helper at a server's @fugood/whisper.node
// when nothing nearer has it.
func z2WhisperModule(t *testing.T) {
	if os.Getenv("ALMA_WHISPER_MODULE") != "" {
		return
	}
	if _, m := spFindWhisper(); m != "" {
		return
	}
	home, _ := os.UserHomeDir()
	ms, _ := filepath.Glob(filepath.Join(home, "alma-srv*", "node_modules", "@fugood", "whisper.node"))
	for _, m := range ms {
		if spIsFile(filepath.Join(m, "package.json")) {
			t.Setenv("ALMA_WHISPER_MODULE", m)
			return
		}
	}
	t.Skip("no @fugood/whisper.node")
}

// TestE2EZ2Whisper records the spoken phrase and checks Whisper's text
// in the composer.
func TestE2EZ2Whisper(t *testing.T) {
	pcm := z2SpeechWAV(t)
	base, _, _ := spE2ESetup(t, false, nil)
	z2WhisperModule(t)
	z2WhisperModel(t, base, "base")
	node, module := spFindWhisper()
	t.Logf("whisper: node %s, module %s", node, module)

	oldSrc, oldTr := spOpenSource, spNewTranscriber
	spOpenSource = func(onFrames func([]float32)) (spSource, error) { return z2StartSpeech(pcm, onFrames), nil }
	spNewTranscriber = func(ctx context.Context) spTranscriber { return &spNodeWhisper{ctx: ctx} }
	t.Cleanup(func() { spOpenSource, spNewTranscriber = oldSrc, oldTr })

	a, tt, p := spE2EApp(t, base)
	a.draft[a.current] = ""
	r := spMic(t, tt)
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	p.until(t, "recording", 60*time.Second, tt, func() bool { return a.sp.phase == spRecording || a.sp.err != "" })
	if a.sp.err != "" {
		t.Fatalf("start: %s", a.sp.err)
	}
	clip := time.Duration(len(pcm)) * time.Second / spRate
	spPause(t, p, tt, 300*time.Millisecond+clip+700*time.Millisecond)
	tt.Advance(300 * time.Millisecond)
	if lv := a.spLevelNow(); lv > 0.2 {
		t.Logf("level after the phrase = %v", lv)
	}
	r = spMic(t, tt)
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	if a.sp.phase != spProcessing {
		t.Fatalf("phase after stop = %d, want processing", a.sp.phase)
	}
	tt.Advance(400 * time.Millisecond)
	shot(t, tt, "z2whisper-processing")
	started := time.Now()
	p.until(t, "transcript", 120*time.Second, tt, func() bool { return a.sp.phase == spIdle })
	got := a.draft[a.current]
	t.Logf("transcript (%.1fs): %q", time.Since(started).Seconds(), got)
	if dir := os.Getenv("ALMA_E2E_SHOTS"); dir != "" {
		_ = os.WriteFile(filepath.Join(dir, "z2whisper-transcript.txt"), []byte(got+"\n"), 0o644)
	}
	if a.sp.err != "" {
		t.Fatalf("whisper error: %s", a.sp.err)
	}
	norm := strings.ToLower(got)
	for _, w := range []string{"quick", "brown", "fox", "lazy", "dog"} {
		if !strings.Contains(norm, w) {
			t.Errorf("transcript %q lacks %q", got, w)
		}
	}
	tt.Move(600, 300)
	tt.Advance(500 * time.Millisecond)
	shot(t, tt, "z2whisper-inserted")
}
