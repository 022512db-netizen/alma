package app

import (
	"encoding/json"
	"net/http"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"
)

// speechServerMerge is electron/server.ts updateSettings' deepMerge (and
// server-go settings.deepMerge): plain objects merge, anything else, null
// included, replaces; a key the patch leaves out is kept.
func speechServerMerge(target, source map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range target {
		out[k] = v
	}
	for k, v := range source {
		so, sok := v.(map[string]any)
		to, tok := target[k].(map[string]any)
		if sok && tok {
			out[k] = speechServerMerge(to, so)
		} else {
			out[k] = v
		}
	}
	return out
}

// X: @gpt666666 — a model, voice or speaking style emptied under Advanced
// stays empty: the save clears it on the server (null, which the deep merge
// takes), a reload shows the provider's default as the placeholder again,
// and the server then reads it as unset.
func TestVoiceClearedFieldsStayEmpty(t *testing.T) {
	sAdvOpen = map[string]bool{"whisper-dashscope": true, "tts-dashscope": true}
	t.Cleanup(func() { sAdvOpen = map[string]bool{} })
	var mu sync.Mutex
	stored := map[string]any{
		"general": map[string]any{"theme": "light"},
		"whisper": map[string]any{"enabled": true, "provider": "dashscope"},
		"tts":     map[string]any{"provider": "dashscope"},
		"speechProviders": map[string]any{"dashscope": map[string]any{
			"apiKey":          "sk-e2e-not-a-key",
			"sttModel":        "fun-asr",
			"ttsModel":        "qwen-audio-3.0-tts-plus",
			"ttsVoice":        "longanlingxi",
			"ttsInstructions": "四川话",
		}},
	}
	snapshot := func() map[string]any {
		mu.Lock()
		defer mu.Unlock()
		b, _ := json.Marshal(stored)
		var out map[string]any
		_ = json.Unmarshal(b, &out)
		return out
	}
	sh := newSettingsHarnessWith(t, "whisper", 2400, func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodPut && r.URL.Path == "/api/settings" {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			stored = speechServerMerge(stored, body)
			mu.Unlock()
		}
		return false
	})
	sh.a.settingsTree = snapshot()
	sh.frames(30)

	clear := func(label string) {
		t.Helper()
		rs := sh.tt.FindAll(label)
		if len(rs) == 0 {
			t.Fatalf("no field %q: %q", label, sh.tt.Texts())
		}
		r := rs[len(rs)-1]
		sh.tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
		sh.frames(3)
		sh.tt.Key(ui.Cmd, ui.KeyA)
		sh.tt.Key(0, ui.KeyBackspace)
		sh.frames(3)
	}
	// The style first: it is shown only for a model that takes one, and
	// the default model takes none.
	clear("e.g. Warm and calm, unhurried")
	clear("Cherry")
	clear("qwen3-tts-flash")
	clear("qwen3-asr-flash")
	sh.tt.Key(0, ui.KeyTab) // leave the field: the save goes at once
	for i := 0; i < 300; i++ {
		sh.frames(1)
		if !sh.a.sw.dirty() && !sh.a.sw.saving {
			break
		}
	}
	if sh.a.sw.dirty() || sh.a.sw.saving {
		t.Fatalf("not saved: %#v", sh.a.sw.get("speechProviders"))
	}

	// What the server holds after the merge, as GET answers it.
	got := snapshot()
	ds := got["speechProviders"].(map[string]any)["dashscope"].(map[string]any)
	for _, k := range []string{"sttModel", "ttsModel", "ttsVoice", "ttsInstructions"} {
		if v, ok := ds[k]; ok && v != nil && v != "" {
			t.Errorf("server kept %s = %#v", k, v)
		}
	}
	if ds["apiKey"] != "sk-e2e-not-a-key" {
		t.Errorf("the key went with them: %#v", ds)
	}

	// A reload: a fresh window over the server's settings.
	re := newSettingsHarness(t, "whisper", 2400)
	re.a.settingsTree = got
	re.frames(30)
	for _, old := range []string{"fun-asr", "qwen-audio-3.0-tts-plus", "longanlingxi", "四川话"} {
		if re.tt.HasText(old) {
			t.Errorf("%q is back after a reload", old)
		}
	}
	for _, path := range []string{"sttModel", "ttsModel", "ttsVoice", "ttsInstructions"} {
		if v := re.a.sw.str("speechProviders.dashscope." + path); v != "" {
			t.Errorf("%s reads %q after a reload", path, v)
		}
	}
}
