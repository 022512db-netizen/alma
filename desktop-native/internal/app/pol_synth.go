package app

import (
	"fmt"
	"math"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/yetone/alma/desktop-native/internal/api"
)

// Streaming sound effects, as response.tsx drives chatSynthManager: while
// the open thread's reply streams, every second new character asks for a
// note; playNote drops notes closer than 90ms apart and caps the voices
// at 16, and plays a random note of the scale for a '32n'. Enabled only
// when chat.soundEffects.enabled and synthPreset != "off".
//
// Tone.js has no counterpart here, so each (preset, volume, note) is
// rendered once with the settings demo's chain (settings_chat_synth.go)
// into a cached WAV and handed to the platform player.

const (
	polSynthMinGap = 90 * time.Millisecond // minTimeBetweenNotes
	polSynthVoices = 16                    // VOICE_COUNT
)

type polSynthState struct {
	msgID string
	chars int
	last  time.Time
}

var (
	polSynthMu     sync.Mutex
	polSynthFiles  = map[string]string{}
	polSynthActive atomic.Int32
)

// polSynthOnDeltas is called with a live message's deltas: it counts the
// streamed text characters of the open thread and plays notes.
func (a *App) polSynthOnDeltas(threadID, messageID string, ds []api.Delta) {
	if threadID == "" || threadID != a.current {
		return
	}
	n := 0
	for i := range ds {
		if ds[i].Type == "text_append" && (ds[i].PartType == "" || ds[i].PartType == "text") {
			n += len([]rune(ds[i].Text))
		}
	}
	if n == 0 {
		return
	}
	enabled, _ := a.polSetting("chat", "soundEffects", "enabled").(bool)
	preset, _ := a.polSetting("chat", "soundEffects", "synthPreset").(string)
	if !enabled || preset == "off" {
		return
	}
	if preset == "" {
		preset = "classic"
	}
	volume := 0.5
	if v, ok := a.polSetting("chat", "soundEffects", "volume").(float64); ok {
		volume = v
	}
	st := &a.pol().synth
	if st.msgID != messageID {
		st.msgID, st.chars = messageID, 0
	}
	play := false
	for range n {
		st.chars++
		if st.chars%2 == 0 {
			play = true
		}
	}
	if !play {
		return
	}
	now := time.Now()
	if !st.last.IsZero() && now.Sub(st.last) < polSynthMinGap {
		return
	}
	st.last = now
	polSynthPlay(preset, volume, rand.Intn(len(chatSynthNotes)))
}

// polSynthPlay plays one cached note; headless it does nothing.
func polSynthPlay(preset string, volume float64, note int) {
	if !mygo.App.IsReady() || volume <= 0 {
		return
	}
	if z2SynthNote(preset, volume, note) {
		return
	}
	if polSynthActive.Load() >= polSynthVoices {
		return
	}
	polSynthActive.Add(1)
	go func() {
		defer polSynthActive.Add(-1)
		path, err := polSynthFile(preset, volume, note)
		if err != nil {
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
			gd1HideConsole(cmd) // powershell on Windows: no window per sound
			if cmd.Run() == nil {
				return
			}
		}
	}()
}

func polSynthFile(preset string, volume float64, note int) (string, error) {
	vol := math.Round(volume*20) / 20
	key := fmt.Sprintf("%s-%.2f-%d", preset, vol, note)
	polSynthMu.Lock()
	defer polSynthMu.Unlock()
	if p, ok := polSynthFiles[key]; ok {
		return p, nil
	}
	path := filepath.Join(os.TempDir(), "alma-synth-note-"+key+".wav")
	if err := os.WriteFile(path, chatSynthWAV(polSynthNote(preset, vol, note)), 0o600); err != nil {
		return "", err
	}
	polSynthFiles[key] = path
	return path, nil
}

// polSynthNote renders one '32n' note through the preset's chain
// (filter, tremolo, reverb) at the manager's gain.
func polSynthNote(preset string, volume float64, note int) []float64 {
	ps, ok := chatSynthTable[preset]
	if !ok {
		ps = chatSynthTable["classic"]
	}
	const gate = 0.0625
	n := int((gate + ps.r + ps.reverbDecay) * chatSynthRate)
	dry := make([]float64, n)
	chatSynthVoice(dry, 0, chatSynthNotes[note%len(chatSynthNotes)], gate, ps)
	for k := 0; k < ps.poles; k++ {
		chatSynthLowpass(dry, ps.cutoff)
	}
	for i := range dry {
		t := float64(i) / chatSynthRate
		lfo := 0.5 + 0.5*math.Sin(2*math.Pi*ps.tremF*t)
		dry[i] *= 1 - ps.tremDepth*lfo
	}
	wet := chatSynthReverb(dry, ps.reverbDecay)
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
