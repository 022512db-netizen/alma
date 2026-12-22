package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestBotsQualifyModel: the bot editor shows a bare saved model as the one
// "providerId:modelId" it names (Discord: Pin).
func TestBotsQualifyModel(t *testing.T) {
	ms := []api.Model{
		{ProviderID: "ol", ID: "deepseek-v4.1-flash:1214"},
		{ProviderID: "a", ID: "glm-5.4"},
		{ProviderID: "b", ID: "glm-5.4"},
	}
	for in, want := range map[string]string{
		"":                            "",
		"deepseek-v4.1-flash:1214":    "ol:deepseek-v4.1-flash:1214",
		"ol:deepseek-v4.1-flash:1214": "ol:deepseek-v4.1-flash:1214",
		"glm-5.4":                     "glm-5.4", // two providers have it
		"x:y":                         "x:y",
	} {
		if got := botsQualifyModel(ms, in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}
