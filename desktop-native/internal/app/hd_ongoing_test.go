package app

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func TestHdOgParse(t *testing.T) {
	var v any
	_ = json.Unmarshal([]byte(`{"ongoing":{
		"p1":{"goal":{"objective":" CI is green ","status":"active","since":1000,"at":2000,"checks":3,
			"last":{"at":2000,"met":false,"reason":"Not yet"},"earlier":[{"at":1500,"met":false,"reason":"a"}]},
			"loop":{"prompt":"/babysit-prs","every":1800,"cron":null,"next":5000,"runs":4,"since":900,"last":3000}},
		"p2":{"goal":{"objective":"x","status":"budget_limited","since":1,"at":2,"checks":0,"last":null,"earlier":[],
			"tokenBudget":50000,"tokensUsed":51000,"timeUsedSeconds":600},"loop":null},
		"p3":{"goal":null,"loop":null}
	},"now":6000}`), &v)
	all := hdOgParseAll(v)
	if len(all) != 2 {
		t.Fatalf("want p1 and p2 only, got %v", all)
	}
	p1 := all["p1"]
	if p1.Goal.Objective != "CI is green" || p1.Goal.Checks != 3 || p1.Goal.Last == nil || p1.Goal.Last.Reason != "Not yet" || len(p1.Goal.Earlier) != 1 {
		t.Fatalf("goal: %+v", p1.Goal)
	}
	if p1.Loop.Every != 1800 || p1.Loop.Runs != 4 || p1.Loop.Next != 5000 || p1.Loop.Cron != "" {
		t.Fatalf("loop: %+v", p1.Loop)
	}
	p2 := all["p2"].Goal
	if !p2.held() || p2.active() || p2.TokenBudget != 50000 || p2.TimeUsed != 600 {
		t.Fatalf("codex goal: %+v", p2)
	}
}

func TestHdOgCommand(t *testing.T) {
	for _, c := range []struct{ kind, text, every, want string }{
		{"goal", "all tests pass\nand CI is green ", "", "/goal all tests pass and CI is green"},
		{"loop", "/babysit-prs", "30m", "/loop 30m /babysit-prs"},
		{"loop", "check the deploy", "", "/loop check the deploy"},
		{"goal", "  \n ", "", ""},
	} {
		if got := hdOgCommand(c.kind, c.text, c.every); got != c.want {
			t.Errorf("hdOgCommand(%q, %q, %q) = %q, want %q", c.kind, c.text, c.every, got, c.want)
		}
	}
}

func TestHdOgLabels(t *testing.T) {
	now := time.Date(2026, 12, 5, 14, 34, 0, 0, time.Local)
	g := &hdOgGoal{Status: "active", Since: now.Add(-32 * time.Minute).UnixMilli()}
	if l, span, tone := hdOgGoalLabel(g, now); l != "Goal" || span != "32m" || tone != 0 {
		t.Errorf("active: %q %q %d", l, span, tone)
	}
	for st, want := range map[string]string{"met": "Goal met", "complete": "Goal met", "failed": "Goal failed", "paused": "Paused", "usage_limited": "Usage limit"} {
		if l, _, _ := hdOgGoalLabel(&hdOgGoal{Status: st}, now); l != want {
			t.Errorf("%s: %q, want %q", st, l, want)
		}
	}
	l := &hdOgLoop{Every: 1800, Next: now.Add(6 * time.Minute).UnixMilli()}
	if got := hdOgLoopLabel(l, now); got != "14:40" {
		t.Errorf("loop next: %q", got)
	}
	l.Next = 0
	if got := hdOgLoopLabel(l, now); got != "Every 30m" {
		t.Errorf("loop pace: %q", got)
	}
	if got := hdOgDur(2*time.Hour + 5*time.Minute); got != "2h 5m" {
		t.Errorf("dur: %q", got)
	}
	if hdOgAgent(herdr.ChatPane{Agent: "claude"}) != "claude" || hdOgAgent(herdr.ChatPane{Agent: "pi"}) != "" || hdOgAgent(herdr.ChatPane{Agent: "x", SessionAgent: "codex"}) != "codex" {
		t.Error("hdOgAgent")
	}
}
