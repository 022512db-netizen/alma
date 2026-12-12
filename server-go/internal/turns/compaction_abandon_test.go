package turns

import (
	"strings"
	"testing"
)

// A mid-turn compaction that applied nothing after context_compaction_started
// closes it (or the phone kept "Compacting…" up for the rest of a 44-minute
// turn) and waits the usual gap before the next summary call (Discord: tangcuyu).
func TestAbandonedCompactionClosesTheStrip(t *testing.T) {
	rec := &recThreads{}
	c := &midTurnCompaction{turnID: "turn1", apply: &compactApply{threads: rec, threadID: "t1"}}
	c.abandonCompaction("t1", 7, 380000)

	if len(rec.sent) != 1 || rec.sent[0].typ != "context_compacted" {
		t.Fatalf("broadcasts = %+v, want one context_compacted", rec.sent)
	}
	for _, want := range []string{`"threadId":"t1"`, `"success":false`, `"compactedMessageCount":0`, `"duringMultiTurn":true`, `"originalTokens":380000`} {
		if !strings.Contains(rec.sent[0].data, want) {
			t.Errorf("context_compacted %s lacks %s", rec.sent[0].data, want)
		}
	}
	if c.state.LastCompactionStep == nil || *c.state.LastCompactionStep != 7 {
		t.Fatalf("LastCompactionStep = %v, want 7", c.state.LastCompactionStep)
	}
}
