package app

import (
	"bytes"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// New chats start at the model and depth fixed in Settings → Chat, not at
// whatever the last chat switched to; unset, they keep the last used
// (Discord: Kotori0629).
func TestNewChatDefaults(t *testing.T) {
	a := &App{
		states:       map[string]*threadState{},
		models:       []api.Model{{ProviderID: "p", ID: "a"}, {ProviderID: "p", ID: "b"}, {ProviderID: "p", ID: "c"}},
		defaultModel: "p:b",
		settingsTree: map[string]any{"chat": map[string]any{}},
	}
	a.cmp.effort = map[string]string{}
	a.cmp.lastEffort = "low"

	// Unset: the last used, as before.
	if got := a.pickModelFor(""); got != "p:b" {
		t.Fatalf("unset: model %q, want the last used p:b", got)
	}
	if got := a.cmpEffort("", nil); got != "low" {
		t.Fatalf("unset: effort %q, want the last used low", got)
	}

	a.settingsTree["chat"] = map[string]any{"newChatModel": "p:c", "newChatReasoningEffort": "high"}
	if got := a.pickModelFor(""); got != "p:c" {
		t.Fatalf("fixed: model %q, want p:c", got)
	}
	if got := a.cmpEffort("", nil); got != "high" {
		t.Fatalf("fixed: effort %q, want high", got)
	}

	// Picked on the new chat's box: that one, until the chat starts.
	a.draftModel = "p:a"
	a.cmp.effort[""] = "medium"
	if got := a.pickModelFor(""); got != "p:a" {
		t.Fatalf("picked: model %q, want p:a", got)
	}
	if got := a.cmpEffort("", nil); got != "medium" {
		t.Fatalf("picked: effort %q, want medium", got)
	}
	a.newChatReset()
	if got := a.pickModelFor(""); got != "p:c" {
		t.Fatalf("next new chat: model %q, want p:c again", got)
	}
	if got := a.cmpEffort("", nil); got != "high" {
		t.Fatalf("next new chat: effort %q, want high again", got)
	}

	// A fixed model no longer offered falls back to the last used.
	a.settingsTree["chat"] = map[string]any{"newChatModel": "gone:x"}
	if got := a.pickModelFor(""); got != "p:b" {
		t.Fatalf("unoffered fixed: model %q, want p:b", got)
	}
	// Unset leaves the box's own choice alone after a send.
	a.draftModel = "p:a"
	a.newChatReset()
	if a.draftModel != "p:a" {
		t.Fatalf("unset: reset dropped the box's model")
	}
}

// TestNewChatSettingsShot renders Settings → Chat with the New chats rows,
// into $ALMA_NEWCHAT_SHOTS.
func TestNewChatSettingsShot(t *testing.T) {
	dir := os.Getenv("ALMA_NEWCHAT_SHOTS")
	if dir == "" {
		t.Skip("ALMA_NEWCHAT_SHOTS unset")
	}
	prev := i18n.Language()
	defer i18n.SetLanguage(prev)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{}`)) }))
	defer srv.Close()
	for _, lang := range []string{"en", "zh"} {
		i18n.SetLanguage(lang)
		for _, mode := range []string{"light", "dark"} {
			a := New()
			a.client = api.NewClient(srv.URL)
			a.models = []api.Model{{ProviderID: "anthropic", ProviderName: "Anthropic", ID: "claude-opus-5-5"}, {ProviderID: "openai", ProviderName: "OpenAI", ID: "gpt-5.5"}}
			a.settingsTree = map[string]any{"general": map[string]any{"theme": mode}, "chat": map[string]any{"newChatModel": "anthropic:claude-opus-5-5"}}
			a.themeSetting = mode
			a.showSettings("chat", "")
			tt := ui.NewTester(a.SettingsView, 1100, 800)
			tt.SetScale(2)
			tt.SetDark(mode == "dark")
			for i := 0; i < 60; i++ {
				time.Sleep(time.Millisecond)
				tt.Advance(8 * time.Millisecond)
				tt.Frame()
			}
			var buf bytes.Buffer
			if err := png.Encode(&buf, tt.Image()); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "newchat-"+mode+"-"+lang+".png"), buf.Bytes(), 0o644); err != nil {
				t.Fatal(err)
			}
			a.Close()
		}
	}
}
