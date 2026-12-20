package acpsession

import (
	"context"
	"runtime"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

// xiaoyumuxi: 200K set on a Claude Code model, the bundled Claude Code
// ignored it and the thread grew to 305,922 tokens. Past the set window
// the next prompt is preceded by /compact.
func TestCompactGuardReadsWindowAndContext(t *testing.T) {
	str := func(s string) *string { return &s }
	for in, want := range map[string]int{"200000": 200000, "200k": 200000, "1M": 1000000, " 150_000 ": 150000} {
		if w, ok := CompactWindowOf(map[string]*string{"CLAUDE_CODE_AUTO_COMPACT_WINDOW": str(in)}); !ok || w != want {
			t.Fatalf("%q → %d %v", in, w, ok)
		}
	}
	for _, in := range []string{"auto", "", "12"} {
		if _, ok := CompactWindowOf(map[string]*string{"CLAUDE_CODE_AUTO_COMPACT_WINDOW": str(in)}); ok {
			t.Fatalf("%q read as a window", in)
		}
	}
	if _, ok := CompactWindowOf(nil); ok {
		t.Fatal("no env read as a window")
	}
	if u, ok := UsedOf(map[string]any{"sessionUpdate": "usage_update", "used": 305922.0}); !ok || u != 305922 {
		t.Fatalf("used = %d %v", u, ok)
	}
	if u, ok := UsedOf(map[string]any{"sessionUpdate": "usage_update", "used": 0.0}); !ok || u != 0 {
		t.Fatal("0 after compacting is not kept")
	}
	if !CompactDue(305922, 200000) || !CompactDue(180000, 200000) || CompactDue(150000, 200000) || CompactDue(1, 0) {
		t.Fatal("due at 90% of the window")
	}

	s := &Session{Config: SessionConfig{APIProviderEnv: map[string]*string{"CLAUDE_CODE_AUTO_COMPACT_WINDOW": str("200000")}}}
	if s.compactDue() {
		t.Fatal("due before the agent reported its context")
	}
	s.noteContextUsed(map[string]any{"sessionUpdate": "usage_update", "used": 305922.0})
	if !s.compactDue() {
		t.Fatal("not due at 305,922 of 200K")
	}
	s.noteContextUsed(map[string]any{"sessionUpdate": "usage_update", "used": 40000.0})
	if s.compactDue() {
		t.Fatal("due after compacting")
	}
	s.Config.APIProviderEnv = nil
	s.noteContextUsed(map[string]any{"sessionUpdate": "usage_update", "used": 305922.0})
	if s.compactDue() {
		t.Fatal("due with no window set")
	}
}

func TestCompactFirstSendsCompactUnderTheGuard(t *testing.T) {
	m := NewManager(ManagerDeps{Host: Host{GOOS: runtime.GOOS, Home: t.TempDir(), Getenv: func(string) string { return "" }}, TurnDir: t.TempDir()})
	s := &Session{Key: "k", Agent: &mgrAgent{}}
	s.Guard = NewTurnGuard(m.hooks(s), -1)
	var sent []string
	send := func(sid, text string) (*jsjson.Object, error) {
		sent = append(sent, sid+" "+text)
		return jsjson.Obj("stopReason", "end_turn"), nil
	}
	if !m.compactFirst(context.Background(), s, send, "s1") {
		t.Fatal("a live turn was taken for stopped")
	}
	if len(sent) != 1 || sent[0] != "s1 /compact" {
		t.Fatalf("sent = %v", sent)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if m.compactFirst(ctx, s, send, "s1") {
		t.Fatal("a stopped turn still sends its prompt")
	}
}
