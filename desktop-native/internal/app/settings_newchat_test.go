package app

import (
	"bytes"
	"context"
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

// A model switched to in a chat that was already going is the next new
// chat's too, saved to chat.defaultModel; before, only the model a chat was
// started with was, so each new chat needed the model picked again
// (Discord: xiaoyumuxi).
func TestModelPickedInAChatIsTheNextNewChats(t *testing.T) {
	saved := make(chan string, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/settings" {
			var buf bytes.Buffer
			_, _ = buf.ReadFrom(r.Body)
			saved <- buf.String()
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	a := &App{
		states:       map[string]*threadState{},
		models:       []api.Model{{ProviderID: "p", ID: "a"}, {ProviderID: "p", ID: "b"}},
		defaultModel: "p:a",
		settingsTree: map[string]any{"chat": map[string]any{"enterToSend": true}},
	}
	a.client = api.NewClient(srv.URL)
	a.ctx = context.Background()
	a.cmp.effort = map[string]string{}

	a.cmpPickModel("t1", "p:b")
	if got := a.pickModelFor(""); got != "p:b" {
		t.Fatalf("next new chat: model %q, want p:b, picked in a chat", got)
	}
	select {
	case body := <-saved:
		if !bytes.Contains([]byte(body), []byte(`"defaultModel":"p:b"`)) || !bytes.Contains([]byte(body), []byte(`"enterToSend":true`)) {
			t.Fatalf("settings saved %s, want chat.defaultModel p:b beside the other chat settings", body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("chat.defaultModel was not saved")
	}

	// The new-chat box holding a model of its own follows the pick too.
	a.draftModel = "p:a"
	a.cmpPickModel("t1", "p:a")
	if a.draftModel != "p:a" || a.pickModelFor("") != "p:a" {
		t.Fatalf("box %q, next %q, want p:a", a.draftModel, a.pickModelFor(""))
	}
	a.cmpPickModel("t1", "p:b")
	if a.draftModel != "p:b" {
		t.Fatalf("box kept %q after a pick in a chat, want p:b", a.draftModel)
	}
}
