package providers

import (
	"net/http"
	"testing"
)

// TestMagpieAgentUA: a request with a Magpie gateway key names Alma first,
// so Magpie files an Alma Server's requests under Alma (Discord: dalek).
func TestMagpieAgentUA(t *testing.T) {
	for _, tc := range []struct {
		h    map[string]string
		want string
		ok   bool
	}{
		{map[string]string{"Authorization": "Bearer sk-magpie-key-abc", "User-Agent": "ai-sdk/openai/3.0.1"}, "Alma ai-sdk/openai/3.0.1", true},
		{map[string]string{"X-Api-Key": "sk-magpie-old"}, "Alma", true},
		{map[string]string{"X-Goog-Api-Key": "sk-magpie-key-g", "User-Agent": "ai-sdk/google"}, "Alma ai-sdk/google", true},
		{map[string]string{"Authorization": "Bearer sk-openai", "User-Agent": "ai-sdk/openai"}, "", false},
		{map[string]string{"Authorization": "Bearer magpie-alma"}, "", false},
		{map[string]string{"Authorization": "Bearer sk-magpie-key-a", "User-Agent": "Alma/1 x"}, "", false},
	} {
		h := http.Header{}
		for k, v := range tc.h {
			h.Set(k, v)
		}
		got, ok := magpieAgentUA(h)
		if got != tc.want || ok != tc.ok {
			t.Errorf("%v: %q %v, want %q %v", tc.h, got, ok, tc.want, tc.ok)
		}
	}
}
