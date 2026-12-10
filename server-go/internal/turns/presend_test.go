package turns

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func presendParse(t *testing.T, s string) any {
	t.Helper()
	v, err := jsonx.Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestPresendLocaleNumber(t *testing.T) {
	for in, want := range map[float64]string{
		0: "0", 7: "7", 999: "999", 1000: "1,000", 190020: "190,020", 1234567: "1,234,567",
		-1500: "-1,500", 12.5: "12.5", 1234.5678: "1,234.568",
	} {
		if got := localeNumber(in); got != want {
			t.Errorf("localeNumber(%v) = %q, want %q", in, got, want)
		}
	}
}

func TestPresendCompactableKeepTurns(t *testing.T) {
	msgs := presendParse(t, `[
		{"role":"user","parts":[{"type":"text","text":"a"}]},
		{"role":"assistant","parts":[{"type":"text","text":"b"}]},
		{"role":"user","metadata":{"isCompactionSummary":true},"parts":[{"type":"text","text":"s"}]},
		{"role":"user","parts":[{"type":"text","text":"c"}]},
		{"role":"user","parts":[{"type":"text","text":"d"}]}
	]`).([]any)
	for cfg, want := range map[float64]float64{4: 2, 1: 1, 0: 1, 2: 2} {
		got, err := compactableKeepTurns(msgs, cfg)
		if err != nil || got != want {
			t.Errorf("compactableKeepTurns(%v) = %v, %v; want %v", cfg, got, err, want)
		}
	}
	if got, _ := compactableKeepTurns(msgs[:1], 4); got != 1 {
		t.Errorf("one turn: %v, want 1", got)
	}
}

func TestPresendMarks(t *testing.T) {
	rows := presendParse(t, `[
		{"id":"T--a","uiId":"a","role":"user"},
		{"id":"T--b","uiId":"b","role":"assistant"},
		{"id":"T--c","uiId":"c","role":"user"},
		{"id":"T--d","uiId":"d","role":"assistant"}
	]`).([]any)
	res := &UICompactResult{
		CompactedMessageIDs: []string{"b", "a"},
		PartialCompactions:  []UIPartialCompaction{{MessageID: "c", KeepFromPart: 2}},
	}
	marks, ids := presendMarks("T", res, rows)
	if got := strings.Join(ids, ","); got != "T--a,T--b,T--c" {
		t.Fatalf("ids %s", got)
	}
	want := `[{"id":"T--a","patch":{"isCompacted":true}},{"id":"T--b","patch":{"isCompacted":true}},{"id":"T--c","patch":{"compactedPartsBefore":2}}]`
	if got := jsonx.MarshalString(marks); got != want {
		t.Fatalf("marks %s", got)
	}
}

func TestPresendRebuildCompacted(t *testing.T) {
	msgs := presendParse(t, `[
		{"id":"u1","role":"user","parts":[{"type":"text","text":"1"}]},
		{"id":"a1","role":"assistant","parts":[{"type":"text","text":"x"},{"type":"reasoning","text":"r","providerMetadata":{"anthropic":{"signature":"sig1"}}},{"type":"text","text":"y"}]},
		{"id":"u2","role":"user","parts":[{"type":"text","text":"2"}]}
	]`).([]any)
	zero := 0
	res := &UICompactResult{
		Head: []json.RawMessage{json.RawMessage(`{"id":"sum","role":"user","parts":[{"type":"text","text":"S"}]}`)},
		Keep: UIKeep{TurnUser: &zero, Split: &UIKeepSplit{Index: 1, FromPart: 1}, From: 2},
	}
	out, err := rebuildCompacted(msgs, res)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, m := range out {
		o, _ := jsonx.AsObject(m)
		ids = append(ids, o.Val("id").(string))
	}
	if got := strings.Join(ids, ","); got != "sum,u1,a1,u2" {
		t.Fatalf("ids %s", got)
	}
	split, _ := jsonx.AsObject(out[2])
	if n := len(split.Val("parts").([]any)); n != 2 {
		t.Fatalf("split parts %d", n)
	}
	orig, _ := jsonx.AsObject(msgs[1])
	if n := len(orig.Val("parts").([]any)); n != 3 {
		t.Fatalf("the original message changed: %d parts", n)
	}
	if got := strings.Join(uiThinkingSignatures(out), ","); got != "sig1" {
		t.Fatalf("signatures %q", got)
	}
	if _, err := rebuildCompacted(msgs, &UICompactResult{Keep: UIKeep{From: 4}}); err == nil {
		t.Fatal("an index past the messages was accepted")
	}
}

func TestPresendOriginalTokens(t *testing.T) {
	rows := presendParse(t, `[
		{"role":"assistant","metadata":{"usage":{"inputTokens":100,"outputTokens":10}}},
		{"role":"assistant","metadata":{"usage":{"inputTokens":0}}},
		{"role":"user","metadata":{"usage":{"inputTokens":999999}}}
	]`).([]any)
	if got, want := presendOriginalTokens(50, rows), computeTotalContextTokens(100, 10, 0); got != want {
		t.Fatalf("got %v want %v", got, want)
	}
	if got := presendOriginalTokens(1e9, rows); got != 1e9 {
		t.Fatalf("got %v", got)
	}
}

func TestPresendChildEnv(t *testing.T) {
	t.Setenv("ALMA_NODE_GEN_PRESEND_COMPACT", "")
	t.Setenv("ALMA_NODE_GEN_OWNER", "")
	t.Setenv("ALMA_NODE_GEN_REGISTRY", "")
	t.Setenv("ALMA_NODE_TURN_PRESEND_READ", "")
	env := PresendCompactInRunnerChildEnv([]string{"A=1", PresendCompactInRunnerEnv + "=0", PresendReadEnv + "=0"}, true)
	if strings.Join(env, " ") != "A=1 "+PresendCompactInRunnerEnv+"=1 "+PresendReadEnv+"=1" {
		t.Fatalf("env %v", env)
	}
	t.Setenv("ALMA_NODE_TURN_PRESEND_READ", "1")
	if env := PresendCompactInRunnerChildEnv(nil, true); strings.Join(env, " ") != PresendCompactInRunnerEnv+"=1" {
		t.Fatalf("G215 off: env %v", env)
	}
	t.Setenv("ALMA_NODE_TURN_PRESEND_READ", "")
	for _, k := range []string{"ALMA_NODE_GEN_PRESEND_COMPACT", "ALMA_NODE_GEN_OWNER", "ALMA_NODE_GEN_REGISTRY"} {
		t.Setenv(k, "1")
		if env := PresendCompactInRunnerChildEnv(nil, true); len(env) != 0 {
			t.Fatalf("%s=1: env %v", k, env)
		}
		t.Setenv(k, "")
	}
	if env := PresendCompactInRunnerChildEnv(nil, false); len(env) != 0 {
		t.Fatalf("no Go turns: env %v", env)
	}
}

// TestPresendStateRidesOnce: the pre-send state goes on one frame only, and
// a frame that did not reach Node hands it to the next.
func TestPresendStateRidesOnce(t *testing.T) {
	tn := &turn{}
	if s := tn.takePresendState(); s != nil {
		t.Fatalf("empty turn: %s", s)
	}
	tn.setPresendState([]byte(`{"thrash":"delete"}`))
	first := tn.takePresendState()
	if string(first) != `{"thrash":"delete"}` {
		t.Fatalf("first take: %s", first)
	}
	if s := tn.takePresendState(); s != nil {
		t.Fatalf("second take: %s", s)
	}
	tn.restorePresendState(first)
	if s := tn.takePresendState(); string(s) != `{"thrash":"delete"}` {
		t.Fatalf("after a failed frame: %s", s)
	}
	tn.restorePresendState(nil)
	if s := tn.takePresendState(); s != nil {
		t.Fatalf("restoring nothing: %s", s)
	}
}
