package app

import (
	"encoding/json"
	"net/http"
	"sync"
	"testing"
)

// OpenAI Compatible on Speech Input (X: @Oxidane1): any service answering
// /audio/transcriptions. The page shows Base URL, Model and an optional API
// Key at once, with no Advanced fold; Test Recognition appears once the
// Base URL is set and sends the fields as typed, with no key needed.
func TestVoiceOpenAICompatSettings(t *testing.T) {
	var mu sync.Mutex
	var bodies []map[string]any
	sh := newSettingsHarnessWith(t, "whisper", 1400, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/api/speech/test" {
			return false
		}
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		mu.Lock()
		bodies = append(bodies, b)
		mu.Unlock()
		w.Write([]byte(`{"ok":true,"text":"希望你以后能够做得比我还好"}`))
		return true
	})
	s := &sh.a.sw
	s.set("whisper.enabled", true)
	s.set("whisper.provider", "openai-compatible")
	sh.frames(30)
	for _, w := range []string{"OpenAI Compatible", "Base URL", "http://localhost:8000/v1", "Model", "whisper-1", "API Key", "Optional"} {
		if !sh.tt.HasText(w) {
			t.Errorf("no %q: %q", w, sh.tt.Texts())
		}
	}
	for _, w := range []string{"Advanced", "Test Recognition"} {
		if sh.tt.HasText(w) {
			t.Errorf("%q before a Base URL is set", w)
		}
	}

	s.set("speechProviders", map[string]any{"openai-compatible": map[string]any{"baseUrl": "http://127.0.0.1:9000/v1", "sttModel": "sense-voice"}})
	sh.frames(30)
	if !sh.tt.HasText("Test Recognition") {
		t.Fatalf("no Test Recognition: %q", sh.tt.Texts())
	}
	speechShot(sh, "provider-openai-compatible")
	sh.click(t, "Test")
	want := "“希望你以后能够做得比我还好”"
	for i := 0; i < 300 && !sh.tt.HasText(want); i++ {
		sh.frames(1)
	}
	if !sh.tt.HasText(want) {
		t.Fatalf("no %q: %q", want, sh.tt.Texts())
	}
	mu.Lock()
	defer mu.Unlock()
	b := bodies[0]
	cfg, _ := b["config"].(map[string]any)
	if b["provider"] != "openai-compatible" || cfg["baseUrl"] != "http://127.0.0.1:9000/v1" || cfg["sttModel"] != "sense-voice" {
		t.Fatalf("sent provider %v config %v", b["provider"], cfg)
	}
	if _, has := cfg["apiKey"]; has {
		t.Fatalf("sent an empty key: %v", cfg)
	}
}
