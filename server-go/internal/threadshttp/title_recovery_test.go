package threadshttp

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// A startup-recovery injection is not part of the topic: the title runs
// on the rest, and a thread of nothing else gets none (Node's
// scheduleThreadTitleGeneration and generateThreadTitle filter it).
func TestTitleSkipsRecoveryInjected(t *testing.T) {
	parse := func(s string) any {
		v, err := jsonx.Parse([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	rec := parse(`{"id":"r","role":"user","parts":[{"type":"text","text":"[System: The app was restarted mid-task. Continue."}]}`)
	user := parse(`{"id":"u","role":"user","parts":[{"type":"text","text":"plan a trip to Kyoto"}]}`)
	asst := parse(`{"id":"a","role":"assistant","parts":[{"type":"text","text":"[System: The app was restarted mid-task"}]}`)
	got := withoutRecovery([]any{rec, user, asst})
	if len(got) != 2 || got[0] != user || got[1] != asst {
		t.Fatalf("kept %v", got)
	}
	if got := withoutRecovery([]any{rec}); len(got) != 0 {
		t.Fatalf("kept %v", got)
	}
	s := &Service{}
	if r := s.scheduleTitle(t.Context(), "t1", []any{rec}, nil, false); r != "" {
		t.Fatalf("only a recovery turn: %q, want \"\" (nothing to title)", r)
	}
}
