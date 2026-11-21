package turns

import (
	"slices"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/activity/activityhint"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

func TestHashSystemPrompt(t *testing.T) {
	// createHash('sha256').update(s).digest('hex').slice(0, 16) in Node.
	for s, want := range map[string]string{
		"":    "e3b0c44298fc1c14",
		"abc": "ba7816bf8f01cfea",
	} {
		if got := hashSystemPrompt(s); got != want {
			t.Fatalf("%q: got %s, want %s", s, got, want)
		}
	}
}

func TestApplySystemTailInGo(t *testing.T) {
	base := "You are Alma."
	for _, tc := range []struct {
		name string
		tail nodebridge.TurnSystemTail
		want string
	}{
		{"none", nodebridge.TurnSystemTail{}, base},
		{"activity", nodebridge.TurnSystemTail{Activity: true}, base + "\n\n" + activityhint.Capability()},
		{"quick", nodebridge.TurnSystemTail{QuickChat: true}, base + HummingbirdGuidance},
		{"both", nodebridge.TurnSystemTail{Activity: true, QuickChat: true}, base + "\n\n" + activityhint.Capability() + HummingbirdGuidance},
	} {
		tail := tc.tail
		p := &nodebridge.TurnPrepareResponse{TurnID: "t", SystemPrompt: base, SystemTailInGo: &tail,
			CompactOverhead: &nodebridge.CompactOverhead{SystemPromptTokens: 4}}
		applySystemTailInGo(p)
		if p.SystemPrompt != tc.want {
			t.Fatalf("%s: prompt %q", tc.name, p.SystemPrompt)
		}
		if p.SystemTailInGo != nil || p.SystemHashInGo != hashSystemPrompt(tc.want) {
			t.Fatalf("%s: tail %v hash %q", tc.name, p.SystemTailInGo, p.SystemHashInGo)
		}
		if got := p.CompactOverhead.SystemPromptTokens; got != float64(estimateTextTokens(tc.want)) {
			t.Fatalf("%s: overhead %v", tc.name, got)
		}
	}
	if !strings.HasPrefix(HummingbirdGuidance, "\n\n<hummingbird_context_guidance>") {
		t.Fatal("HummingbirdGuidance lost its joining newlines")
	}
}

func TestApplySystemTailInGoLedger(t *testing.T) {
	tail := nodebridge.TurnSystemTail{QuickChat: true}
	final := hashSystemPrompt("S" + HummingbirdGuidance)
	p := &nodebridge.TurnPrepareResponse{TurnID: "t", SystemPrompt: "S", SystemTailInGo: &tail,
		ThinkingLedger: &nodebridge.ThinkingLedgerEntries{
			Invalid:  []string{"inv"},
			Recorded: map[string]string{"same": final, "other": hashSystemPrompt("S"), "inv": final},
		}}
	applySystemTailInGo(p)
	got := slices.Clone(p.StaleThinkingSignatures)
	slices.Sort(got)
	if !slices.Equal(got, []string{"inv", "other"}) {
		t.Fatalf("stale %v", got)
	}
	if p.ThinkingLedger != nil {
		t.Fatal("ledger kept")
	}
}

func TestSystemPromptInRunnerChildEnv(t *testing.T) {
	env := []string{"A=1", SystemPromptInRunnerEnv + "=0"}
	if got := SystemPromptInRunnerChildEnv(env, true); !slices.Equal(got, []string{"A=1", SystemPromptInRunnerEnv + "=1"}) {
		t.Fatalf("on: %v", got)
	}
	if got := SystemPromptInRunnerChildEnv(env, false); !slices.Equal(got, []string{"A=1"}) {
		t.Fatalf("node turns: %v", got)
	}
	for _, k := range []string{"ALMA_NODE_GEN_SYSTEM_PROMPT", "ALMA_NODE_GEN_OWNER", "ALMA_NODE_GEN_REGISTRY"} {
		t.Setenv(k, "1")
		if got := SystemPromptInRunnerChildEnv(env, true); !slices.Equal(got, []string{"A=1"}) {
			t.Fatalf("%s: %v", k, got)
		}
		t.Setenv(k, "")
	}
}
