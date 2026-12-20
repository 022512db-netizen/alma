package herdr

import (
	"os"
	"path/filepath"
	"testing"
)

// Claude's aliases are labelled with the models a gateway points them at
// (Discord: jym), as claudeModels in agent-models.ts does.
func TestClaudeModelsLabelAliases(t *testing.T) {
	home := t.TempDir()
	none := ""
	roots := AgentConfigRoots{Env: map[string]string{}, Home: home, Managed: &none}
	if got := ClaudeModels(roots); len(got) != len(claudeModels) || got[0].Label != "Opus" {
		t.Fatalf("nothing configured = %+v", got)
	}
	os.MkdirAll(filepath.Join(home, ".claude"), 0o755)
	os.WriteFile(filepath.Join(home, ".claude", "settings.json"), []byte(`{"env":{
		"ANTHROPIC_BASE_URL":"http://127.0.0.1:38517",
		"ANTHROPIC_DEFAULT_OPUS_MODEL":"magpie/auto/gpt-6.3-astra",
		"ANTHROPIC_DEFAULT_OPUS_MODEL_NAME":"GPT-6.3 Astra",
		"ANTHROPIC_DEFAULT_SONNET_MODEL":"deepseek-v4.1",
		"ANTHROPIC_SMALL_FAST_MODEL":"kimi-k3"}}`), 0o644)
	got := ClaudeModels(roots)
	label := map[string]string{}
	for _, m := range got {
		label[m.ID] = m.Label
	}
	for id, want := range map[string]string{
		"opus": "Opus · GPT-6.3 Astra", "opus[1m]": "Opus (1M context) · GPT-6.3 Astra",
		"sonnet": "Sonnet · deepseek-v4.1", "haiku": "Haiku",
	} {
		if label[id] != want {
			t.Fatalf("%s = %q, want %q (%+v)", id, label[id], want, got)
		}
	}
	if last := got[len(got)-1]; last.ID != "kimi-k3" || last.Label != "" {
		t.Fatalf("configured model = %+v", last)
	}
	if claudeModels[0].Label != "Opus" {
		t.Fatal("the shared alias list was changed in place")
	}
}
