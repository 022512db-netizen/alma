package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// A model added by hand to a provider can be added to image generation
// from its settings page (Discord: fan).
func TestIgAddOptions(t *testing.T) {
	provs := []api.ProvConfig{
		{ID: "p1", Name: "Mine", Type: "openai", Enabled: true, Models: []string{"gpt-image-2", "my-draw", "chat-x"}},
		{ID: "g", Name: "Gemini", Type: "google", Enabled: true, Models: []string{"gemini-x"}},
		{ID: "off", Name: "Off", Type: "openai", Enabled: false, Models: []string{"m"}},
		{ID: "acp", Name: "Claude Code", Type: "acp", Enabled: true, Models: []string{"sonnet"}},
		{ID: "pl", Name: "Plugin", Type: "plugin", PluginID: "x", Enabled: true, Models: []string{"pm"}},
	}
	have := []api.ImageModel{{Value: "p1:gpt-image-2"}}
	got := igAddOptions(provs, have)
	if len(got) != 2 || got[0].value != "p1:my-draw" || got[1].value != "p1:chat-x" || got[0].label != "my-draw · Mine" {
		t.Fatalf("options = %+v", got)
	}
}

func TestIgMarkImage(t *testing.T) {
	avail := []map[string]any{
		{"id": "a", "capabilityOverrides": map[string]any{"vision": true}},
		{"id": "b"},
	}
	out := igMarkImage(avail, "a")
	over := out[0]["capabilityOverrides"].(map[string]any)
	if over["imageOutput"] != true || over["vision"] != true || len(out) != 2 {
		t.Fatalf("marked = %+v", out)
	}
	if _, ok := avail[0]["capabilityOverrides"].(map[string]any)["imageOutput"]; ok {
		t.Fatal("the stored list was changed in place")
	}
	out = igMarkImage(avail, "new")
	if len(out) != 3 || out[2]["id"] != "new" || out[2]["isManual"] != true ||
		out[2]["capabilityOverrides"].(map[string]any)["imageOutput"] != true {
		t.Fatalf("missing model = %+v", out)
	}
}

// An image endpoint typed into Image Generation becomes a custom provider
// named after its host (Discord: fan).
func TestIgCustomBody(t *testing.T) {
	b := igCustomBody(" https://img.example.com/v1/ ", " sk-1 ")
	if b["type"] != "custom" || b["baseURL"] != "https://img.example.com/v1" || b["apiKey"] != "sk-1" ||
		b["name"] != "img.example.com" || b["enabled"] != true || b["imageGenerationMode"] != "sync" {
		t.Fatalf("body = %+v", b)
	}
	if b := igCustomBody("not a url", ""); b["name"] != "not a url" {
		t.Fatalf("fallback name = %v", b["name"])
	}
}
