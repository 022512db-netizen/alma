package app

import (
	"strings"
	"testing"
)

// TestSpeechProviderPick: picking a cloud Read Aloud provider keeps the
// on-device one in tts.deviceProvider, and picking On-device puts it back.
func TestSpeechProviderPick(t *testing.T) {
	s := &settingsWindow{}
	s.begin(map[string]any{"tts": map[string]any{"provider": "openai", "voiceId": "v1"}})
	ttsPickProvider(s, "deepgram")
	if s.str("tts.provider") != "deepgram" || s.str("tts.deviceProvider") != "openai" || s.str("tts.voiceId") != "v1" {
		t.Fatalf("after deepgram: %#v", s.get("tts"))
	}
	if s.ttsCloudProvider() != "deepgram" {
		t.Fatalf("cloud provider = %q", s.ttsCloudProvider())
	}
	// Cloud to cloud keeps the on-device one.
	ttsPickProvider(s, "doubao")
	if s.str("tts.deviceProvider") != "openai" {
		t.Fatalf("after doubao: %#v", s.get("tts"))
	}
	ttsPickProvider(s, "")
	if s.str("tts.provider") != "openai" || s.get("tts.deviceProvider") != nil || s.ttsCloudProvider() != "" {
		t.Fatalf("after on-device: %#v", s.get("tts"))
	}
	// Nothing stashed: the default on-device provider.
	s = &settingsWindow{}
	s.begin(map[string]any{"tts": map[string]any{"provider": "soniox"}})
	ttsPickProvider(s, "")
	if s.str("tts.provider") != "elevenlabs" {
		t.Fatalf("restore without a stash: %#v", s.get("tts"))
	}
}

// TestSpeechProviderKeyed: dictation goes to the server only for a picked
// provider with its key set.
func TestSpeechProviderKeyed(t *testing.T) {
	for _, c := range []struct {
		tree map[string]any
		want bool
	}{
		{map[string]any{}, false},
		{map[string]any{"whisper": map[string]any{"provider": "local"}}, false},
		{map[string]any{"whisper": map[string]any{"provider": "deepgram"}}, false},
		{map[string]any{"whisper": map[string]any{"provider": "deepgram"}, "speechProviders": map[string]any{"deepgram": map[string]any{"apiKey": "  "}}}, false},
		{map[string]any{"whisper": map[string]any{"provider": "nope"}, "speechProviders": map[string]any{"nope": map[string]any{"apiKey": "k"}}}, false},
		{map[string]any{"whisper": map[string]any{"provider": "dashscope"}, "speechProviders": map[string]any{"dashscope": map[string]any{"apiKey": "k"}}}, true},
	} {
		a := &App{settingsTree: c.tree}
		if got := a.spCloud(); got != c.want {
			t.Errorf("spCloud(%v) = %v, want %v", c.tree, got, c.want)
		}
		s := &settingsWindow{}
		s.begin(c.tree)
		id := s.str("whisper.provider")
		if got := speechCloudProvider(id) && s.speechKeyReady(id); got != c.want {
			t.Errorf("speechKeyReady(%v) = %v, want %v", c.tree, got, c.want)
		}
	}
}

// Read Aloud's Doubao voice is picked from the 2.0 voices; nothing set is
// the server's default (the first), and a voice set by hand under Advanced
// stays a choice of its own (Discord: Kong).
func TestDoubaoVoiceOpts(t *testing.T) {
	cur, opts := doubaoVoiceOpts("")
	if cur != "zh_female_vv_uranus_bigtts" || len(opts) != len(doubaoVoices) {
		t.Fatalf("unset: %q, %d choices", cur, len(opts))
	}
	if sp, _ := speechProviderByID("doubao"); sp.ttsVoice != doubaoVoices[0].value {
		t.Errorf("the first voice %q is not the server's default %q", doubaoVoices[0].value, sp.ttsVoice)
	}
	cur, opts = doubaoVoiceOpts("zh_male_m191_uranus_bigtts")
	if cur != "zh_male_m191_uranus_bigtts" || len(opts) != len(doubaoVoices) {
		t.Errorf("a listed voice: %q, %d choices", cur, len(opts))
	}
	cur, opts = doubaoVoiceOpts("S_abc123")
	if cur != "S_abc123" || opts[0].value != "S_abc123" || len(opts) != len(doubaoVoices)+1 {
		t.Errorf("a cloned voice: %q, %v", cur, opts[0])
	}
	seen := map[string]bool{}
	for _, o := range doubaoVoices {
		if seen[o.value] || !strings.HasSuffix(o.value, "_uranus_bigtts") {
			t.Errorf("voice %q: repeated or not a 2.0 voice", o.value)
		}
		seen[o.value] = true
	}
}
