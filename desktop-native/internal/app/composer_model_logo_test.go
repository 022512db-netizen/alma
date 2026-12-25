package app

import "testing"

// TestAcpModelBrand 验证 ACP 模型按 ID 与名称映射到对应品牌图标。
func TestAcpModelBrand(t *testing.T) {
	cases := []struct {
		id, name, want string
	}{
		{"gemini-4-neon", "Gemini 4 Neon", "Gemini"},
		{"gemini-4-carbon", "Gemini 4 Carbon", "Gemini"},
		{"gemini-helium", "Gemini Helium", "Gemini"},
		{"gemini-4-hydrogen", "Gemini 4 Hydrogen", "Gemini"},
		{"gemini-pro-orchestrator-neon", "Orchestrator (Neon)", "Gemini"},
		{"claude-opus-5-5", "Claude Opus 5.5", "Claude"},
		{"claude-sonnet-5-5", "Claude Sonnet 5.5", "Claude"},
		{"anthropic/claude-opus-5-5", "Claude Opus 5.5", "Claude"},
		{"opus", "Opus 5.5", "Claude"},
		{"sonnet-5-5", "Sonnet 5.5", "Claude"},
		{"gpt-5.4", "GPT-5.4", "OpenAI"},
		{"deepseek-v4", "DeepSeek V4", "DeepSeek"},
		{"default", "Default", ""},
		{"custom-agent", "My Agent", ""},
	}
	for _, tc := range cases {
		got := acpModelBrand(tc.id, tc.name)
		if got != tc.want {
			t.Errorf("acpModelBrand(%q, %q) = %q, want %q", tc.id, tc.name, got, tc.want)
		}
		if got != "" && provBrand(got) == nil {
			t.Errorf("provBrand(%q) returned nil for model %q", got, tc.id)
		}
	}
}
