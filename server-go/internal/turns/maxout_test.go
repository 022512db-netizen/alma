package turns

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestComputeMaxOutputTokens(t *testing.T) {
	str := func(s string) *string { return &s }
	for _, c := range []struct {
		name     string
		req      TurnMaxOutputTokensRequest
		want     string // "" = undefined
		explicit bool
		fallback bool
	}{
		{"anthropic", TurnMaxOutputTokensRequest{ModelID: "claude-x", HasProvider: true, ProviderType: str("anthropic"), EffectiveProviderType: "anthropic", CapsMaxOutputTokens: json.RawMessage("64000")}, "64000", true, false},
		{"claude-subscription", TurnMaxOutputTokensRequest{ModelID: "c", HasProvider: true, ProviderType: str("claude-subscription"), EffectiveProviderType: "claude-subscription", CapsMaxOutputTokens: json.RawMessage("8192")}, "8192", true, false},
		{"anthropic, no caps", TurnMaxOutputTokensRequest{ModelID: "c", HasProvider: true, ProviderType: str("anthropic"), EffectiveProviderType: "anthropic"}, "", true, false},
		{"plugin anthropic sdk", TurnMaxOutputTokensRequest{ModelID: "c", EffectiveProviderType: "anthropic", CapsMaxOutputTokens: json.RawMessage("100")}, "", false, false},
		{"custom", TurnMaxOutputTokensRequest{ModelID: "m", HasProvider: true, ProviderType: str("custom"), EffectiveProviderType: "custom", CapsMaxOutputTokens: json.RawMessage("100")}, "", false, false},
		{"custom override", TurnMaxOutputTokensRequest{ModelID: "m", HasProvider: true, ProviderType: str("custom"), EffectiveProviderType: "custom", OverrideSet: true, CapsMaxOutputTokens: json.RawMessage("2222")}, "2222", true, false},
		{"plugin override", TurnMaxOutputTokensRequest{ModelID: "m", OverrideSet: true, CapsMaxOutputTokens: json.RawMessage("7")}, "7", true, false},
		{"copilot gpt", TurnMaxOutputTokensRequest{ModelID: "gpt-5", HasProvider: true, ProviderType: str("copilot"), EffectiveProviderType: "copilot", OverrideSet: true, CapsMaxOutputTokens: json.RawMessage("100")}, "", true, false},
		{"copilot GPT is not gpt", TurnMaxOutputTokensRequest{ModelID: "GPT-5", HasProvider: true, ProviderType: str("copilot"), EffectiveProviderType: "copilot", OverrideSet: true, CapsMaxOutputTokens: json.RawMessage("100")}, "100", true, false},
		{"copilot claude", TurnMaxOutputTokensRequest{ModelID: "claude", HasProvider: true, ProviderType: str("copilot"), EffectiveProviderType: "copilot", OverrideSet: true, CapsMaxOutputTokens: json.RawMessage("1.5")}, "1.5", true, false},
		{"null caps", TurnMaxOutputTokensRequest{ModelID: "m", OverrideSet: true, CapsMaxOutputTokens: json.RawMessage("null")}, "", false, true},
		{"string caps", TurnMaxOutputTokensRequest{ModelID: "m", OverrideSet: true, CapsMaxOutputTokens: json.RawMessage(`"9"`)}, "", false, true},
	} {
		n, explicit, err := ComputeMaxOutputTokens(&c.req)
		if (err != nil) != c.fallback {
			t.Errorf("%s: err %v", c.name, err)
			continue
		}
		if c.fallback {
			continue
		}
		got := ""
		if n != nil {
			b, _ := json.Marshal(*n)
			got = string(b)
		}
		if got != c.want || explicit != c.explicit {
			t.Errorf("%s: got %q explicit=%v, want %q explicit=%v", c.name, got, explicit, c.want, c.explicit)
		}
	}
}

func TestServeMaxOutputTokens(t *testing.T) {
	for body, want := range map[string]string{
		`{"modelId":"c","hasProvider":true,"providerType":"anthropic","effectiveProviderType":"anthropic","overrideSet":false,"capsMaxOutputTokens":64000}`: `{"result":{"maxOutputTokens":64000,"explicit":true}}`,
		`{"modelId":"c","hasProvider":true,"providerType":"custom","effectiveProviderType":"custom","overrideSet":false,"capsMaxOutputTokens":64000}`:       `{"result":{"maxOutputTokens":null,"explicit":false}}`,
		`{"modelId":"c","hasProvider":false,"providerType":null,"effectiveProviderType":"","overrideSet":true,"capsMaxOutputTokens":null}`:                  `{"fallback":"turnmaxout: capability is null"}`,
	} {
		rec := httptest.NewRecorder()
		ServeMaxOutputTokens(rec, httptest.NewRequest("POST", MaxOutputTokensPath, strings.NewReader(body)))
		if got := rec.Body.String(); got != want {
			t.Errorf("%s:\n got %s\nwant %s", body, got, want)
		}
	}
}

func TestMaxOutputTokensChildEnv(t *testing.T) {
	t.Setenv("ALMA_NODE_TURN_MAX_OUTPUT_TOKENS", "")
	if env := MaxOutputTokensChildEnv([]string{"A=1", MaxOutputTokensEnv + "=old"}, "http://x"); len(env) != 2 || env[1] != MaxOutputTokensEnv+"=http://x" {
		t.Fatalf("env %v", env)
	}
	t.Setenv("ALMA_NODE_TURN_MAX_OUTPUT_TOKENS", "1")
	if env := MaxOutputTokensChildEnv([]string{"A=1", MaxOutputTokensEnv + "=old"}, "http://x"); len(env) != 1 {
		t.Fatalf("kill switch env %v", env)
	}
}
