package cron

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// A proactive bot keeps exactly one check-in routine, in its DM, with the
// current prompt; turning proactive off removes it; deleting it by hand
// tells the server (which turns the bot's proactive off), a sync does not.
func TestBotCheckInRoutine(t *testing.T) {
	h := newHarness(t)
	withBots(h)
	removedBy := make(chan string, 4)
	h.s.BotCheckInRemoved = func(id string) { removedBy <- id }
	checkIns := func() []any {
		var out []any
		for _, j := range h.s.BotRoutines("bot_d") {
			if isBotCheckIn(j) {
				out = append(out, j)
			}
		}
		return out
	}
	if !h.s.SyncBotCheckIn("bot_d", "30 9 * * *", "check in v1") {
		t.Fatal("first sync made nothing")
	}
	if h.s.SyncBotCheckIn("bot_d", "30 9 * * *", "check in v1") {
		t.Fatal("a second sync changed something")
	}
	got := checkIns()
	if len(got) != 1 {
		t.Fatalf("check-ins = %d", len(got))
	}
	j := got[0]
	if get(j, "executionMode") != "main" || get(get(j, "payload"), "systemEvent") != "check in v1" || !isUndef(get(get(j, "payload"), "threadId")) {
		t.Fatalf("check-in job: %s", jsonx.MarshalString(j))
	}
	if !h.s.SyncBotCheckIn("bot_d", "30 9 * * *", "check in v2") || get(get(checkIns()[0], "payload"), "systemEvent") != "check in v2" {
		t.Fatal("prompt not kept current")
	}
	// Another routine of the bot is left alone.
	h.mustAdd(`{"name":"standup","scheduleType":"cron","schedule":"0 9 * * *","executionMode":"main","payload":{"botId":"bot_d","agentTurn":"plan"}}`)
	if !h.s.SyncBotCheckIn("bot_d", "30 9 * * *", "") || len(checkIns()) != 0 || len(h.s.BotRoutines("bot_d")) != 1 {
		t.Fatalf("proactive off: check-ins %d, routines %d", len(checkIns()), len(h.s.BotRoutines("bot_d")))
	}
	select {
	case id := <-removedBy:
		t.Fatalf("a sync's removal reported as the user's: %s", id)
	default:
	}
	h.s.SyncBotCheckIn("bot_d", "30 9 * * *", "check in v2")
	id := get(checkIns()[0], "id")
	o := jsonx.NewObject()
	o.Set("id", id)
	h.s.nodeOp("remove", o)
	if got := <-removedBy; got != "bot_d" {
		t.Fatalf("removed by user → %q", got)
	}
	// The default agent never gets one.
	if h.s.SyncBotCheckIn("alma", "30 9 * * *", "x") || h.s.SyncBotCheckIn("", "30 9 * * *", "x") {
		t.Fatal("default agent got a bot check-in")
	}
}
