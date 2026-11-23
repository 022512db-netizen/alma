package discordbridge

import (
	"crypto/sha256"
	"fmt"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// The commitment prompt is discord-bridge.ts detectCommitment's, byte for
// byte (an editor that trims lines would change it).
func TestCommitmentPromptVerbatim(t *testing.T) {
	sum := fmt.Sprintf("%x", sha256.Sum256([]byte(commitmentPrompt)))
	if sum != commitmentPromptSHA {
		t.Fatalf("commitmentPrompt changed: %s", sum)
	}
}

func TestVoiceDecision(t *testing.T) {
	set := func(v any) *jsonx.Object { return obj("tts", obj("auto", v)) }
	for _, tc := range []struct {
		s     *jsonx.Object
		voice bool
		want  any
	}{
		{jsonx.NewObject(), false, false},
		{jsonx.NewObject(), true, true},
		{set("always"), false, true},
		{set("off"), true, false},
		{set("inbound"), false, false},
		{set("smart"), false, "smart"},
		{set(3.0), true, true},
	} {
		if got := voiceDecision(tc.s, tc.voice); got != tc.want {
			t.Errorf("%s %v: %v", jsonx.Marshal(tc.s), tc.voice, got)
		}
	}
}

// commitmentPromptSHA is the sha256 of discord-bridge.ts's template (origin/main
// 1ee0b8f25), its ${responseText.substring(0, 300)} as %s.
const commitmentPromptSHA = "b48b116a1d60c60910a6cfb1a3fb86c264187396005ccac4d3cb1b2b16ff595b"
