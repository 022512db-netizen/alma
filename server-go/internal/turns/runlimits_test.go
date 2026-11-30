package turns

import (
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

func ip(n int) *int { return &n }

func parseObj(t *testing.T, s string) *jsonx.Object {
	t.Helper()
	v, err := jsonx.Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	o, _ := jsonx.AsObject(v)
	return o
}

func TestRunLimitsOf(t *testing.T) {
	parse := func(s string) *jsonx.Object { return parseObj(t, s) }
	if l := runLimitsOf(parse(`{"chat":{"maxTurnMinutes":30,"maxTurnCostUsd":1.5}}`)); l.MaxMinutes != 30 || l.MaxCostUsd != 1.5 {
		t.Fatalf("got %+v", l)
	}
	for _, s := range []string{`{}`, `{"chat":{}}`, `{"chat":{"maxTurnMinutes":0,"maxTurnCostUsd":-1}}`, `{"chat":{"maxTurnMinutes":"30"}}`} {
		if l := runLimitsOf(parse(s)); l.any() {
			t.Fatalf("%s: got %+v", s, l)
		}
	}
}

func TestTurnLimitsTime(t *testing.T) {
	now := time.Unix(1000, 0)
	waited := time.Duration(0)
	wait := func() (bool, time.Duration) { return false, waited }
	l := newTurnLimits(RunLimits{MaxMinutes: 10}, nil, wait, func() time.Time { return now })
	now = now.Add(9 * time.Minute)
	if l.reached(nil) {
		t.Fatal("reached at 9 min")
	}
	// Five minutes on an approval card do not count.
	now = now.Add(5 * time.Minute)
	waited = 5 * time.Minute
	if l.reached(nil) {
		t.Fatal("time waiting on the user counted")
	}
	now = now.Add(time.Minute)
	if !l.reached(nil) || !strings.Contains(l.message(), "time limit") {
		t.Fatalf("not reached at 10 active min: %q", l.message())
	}
	// A message from the person mid-turn starts the caps again.
	l.restart()
	if l.reached(nil) || l.message() != "" {
		t.Fatal("restart kept the cap")
	}
}

func TestTurnLimitsCost(t *testing.T) {
	price, ok := parseModelPrice(parseObj(t, `{"input":3,"output":15,"cacheRead":0.3}`))
	if !ok {
		t.Fatal("price")
	}
	l := newTurnLimits(RunLimits{MaxCostUsd: 1}, price, nil, nil)
	// 100k uncached input + 10k output = 0.30 + 0.15 = 0.45
	step := &ai.StepResult{Usage: ai.Usage{InputTokens: ip(200_000), InputTokenDetails: ai.InputTokenDetails{NoCacheTokens: ip(100_000), CacheReadTokens: ip(100_000)}, OutputTokens: ip(10_000)}}
	if got := l.stepsCost([]*ai.StepResult{step}); got < 0.479 || got > 0.481 { // + 100k cached at 0.3 = 0.03
		t.Fatalf("cost %v", got)
	}
	if l.reached([]*ai.StepResult{step}) {
		t.Fatal("reached at 0.48")
	}
	l.endCall([]*ai.StepResult{step}) // an auto-continue: the next call counts on top
	if !l.reached([]*ai.StepResult{step, step}) || !strings.Contains(l.message(), "cost limit") {
		t.Fatal("not reached at 1.44")
	}
	// No known price (or included in a plan): the cost cap cannot apply.
	if _, ok := parseModelPrice(parseObj(t, `{"input":0,"output":0}`)); ok {
		t.Fatal("a zero price counted")
	}
	if _, ok := parseModelPrice(nil); ok {
		t.Fatal("nil price counted")
	}
}

// A cap's end is the person's own setting: never retried, whatever number
// the message could hold.
func TestTurnLimitNotRetried(t *testing.T) {
	for _, k := range []string{"time", "cost"} {
		e := &nodebridge.TurnError{Message: turnLimitMessage(k) + " 500 network", Name: turnLimitErrorName}
		if isRetryableTurnError(e) {
			t.Fatalf("%s cap retried", k)
		}
	}
}
