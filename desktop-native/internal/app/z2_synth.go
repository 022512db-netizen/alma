package app

import (
	"fmt"
	"math"
	"math/rand"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo/audio"
)

// Streaming sound effects and the settings preview through the in-process
// mixer, as Tone.js plays them in the renderer's AudioContext: one note
// starts within the output's latency instead of after a player process
// spawns, and overlapping notes mix instead of queueing. The external
// player (polSynthPlay / chatPlayDemo) is only the fallback when no audio
// output can open.

var (
	z2SynthMu     sync.Mutex
	z2SynthSounds = map[string]*audio.Sound{}
	z2SynthVoices atomic.Int32
)

func z2SynthPCM(pcm []float64) []float32 {
	out := make([]float32, len(pcm))
	for i, s := range pcm {
		out[i] = float32(math.Max(-1, math.Min(1, s)))
	}
	return out
}

// z2SynthNote plays one streamed note ('32n' through the preset's chain);
// false leaves it to the external player.
func z2SynthNote(preset string, volume float64, note int) bool {
	if audio.Err() != nil {
		return false
	}
	if z2SynthVoices.Load() >= polSynthVoices {
		return true // VOICE_COUNT reached: the note is skipped
	}
	vol := math.Round(volume*20) / 20
	key := fmt.Sprintf("%s-%.2f-%d", preset, vol, note)
	z2SynthMu.Lock()
	s := z2SynthSounds[key]
	if s == nil {
		s = audio.NewSound(chatSynthRate, 1, z2SynthPCM(polSynthNote(preset, vol, note)))
		z2SynthSounds[key] = s
	}
	z2SynthMu.Unlock()
	z2SynthVoices.Add(1)
	p := s.NewPlayer()
	p.OnEnd(func() { z2SynthVoices.Add(-1) })
	p.Play()
	return true
}

// z2SynthDemo plays the settings preview (five notes 120ms apart).
func z2SynthDemo(preset string, volume float64) bool {
	if audio.Err() != nil {
		return false
	}
	go audio.NewSound(chatSynthRate, 1, z2SynthPCM(chatSynthRender(preset, volume, rand.Intn))).Play()
	return true
}
