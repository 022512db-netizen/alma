package api

import (
	"encoding/json"
	"math"
	"strings"
)

// Voice is metadata.voice: a voice note on a user message (its text is the
// transcript) or an assistant reply read aloud (merged in later by a
// message_updated). The audio lives under /api/gallery/cache/.
type Voice struct {
	URL        string    `json:"url"`
	MediaType  string    `json:"mediaType"`
	DurationMs float64   `json:"durationMs"`
	Waveform   []float64 `json:"waveform"`
}

// VoiceWaveformMax is the most amplitudes a voice note carries.
const VoiceWaveformMax = 64

// Voice returns the message's metadata.voice, if it has a playable one. The
// URL comes back server-relative: the legacy http://localhost:<port>/api/…
// form a server writes for itself is cut to its /api/… path, so it resolves
// against whichever server (or relay) this client talks to, and the cache key
// does not change with the port. The waveform is clipped to 64 values in 0…1.
func (m *Message) Voice() (Voice, bool) {
	var raw json.RawMessage
	if r, ok := m.Metadata.Extra["voice"]; ok {
		raw = r
	} else if len(m.Message.Metadata) > 0 {
		var mm map[string]json.RawMessage
		if json.Unmarshal(m.Message.Metadata, &mm) == nil {
			raw = mm["voice"]
		}
	}
	return DecodeVoice(raw)
}

// DecodeVoice parses a metadata.voice value; see Message.Voice.
func DecodeVoice(raw json.RawMessage) (Voice, bool) {
	if len(raw) == 0 {
		return Voice{}, false
	}
	var w struct {
		URL        string `json:"url"`
		MediaType  string `json:"mediaType"`
		DurationMs any    `json:"durationMs"`
		Waveform   []any  `json:"waveform"`
	}
	if json.Unmarshal(raw, &w) != nil {
		return Voice{}, false
	}
	v := Voice{URL: strings.TrimSpace(w.URL), MediaType: strings.ToLower(strings.TrimSpace(w.MediaType))}
	if mm := loopbackAPI.FindStringSubmatch(v.URL); mm != nil {
		v.URL = mm[1]
	}
	if v.URL == "" {
		return Voice{}, false
	}
	if d, ok := w.DurationMs.(float64); ok && d > 0 && !math.IsInf(d, 0) {
		v.DurationMs = math.Round(d)
	}
	for _, x := range w.Waveform {
		if len(v.Waveform) == VoiceWaveformMax {
			break
		}
		f, _ := x.(float64)
		if math.IsNaN(f) || f < 0 {
			f = 0
		} else if f > 1 {
			f = 1
		}
		v.Waveform = append(v.Waveform, f)
	}
	return v, true
}

// Ext is the file extension the voice's audio is cached under.
func (v Voice) Ext() string {
	switch mt, _, _ := strings.Cut(v.MediaType, ";"); strings.TrimSpace(mt) {
	case "audio/wav", "audio/x-wav", "audio/wave", "audio/vnd.wave":
		return ".wav"
	case "audio/mpeg", "audio/mp3":
		return ".mp3"
	case "audio/mp4", "audio/m4a", "audio/x-m4a", "audio/aac":
		return ".m4a"
	}
	p := v.URL
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		p = p[:i]
	}
	if i := strings.LastIndex(p, "."); i >= 0 && !strings.Contains(p[i:], "/") {
		switch e := strings.ToLower(p[i:]); e {
		case ".wav", ".mp3", ".m4a", ".mp4", ".aac":
			return e
		}
	}
	return ".m4a"
}
