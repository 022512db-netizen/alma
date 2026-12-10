package threads

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

type g249Runner struct{ live, bg bool }

func (r *g249Runner) HoldStop(string) (func(), bool) { return func() {}, true }
func (r *g249Runner) Abort(string)                   {}
func (r *g249Runner) StopGate(string) string         { return "claimed" }
func (r *g249Runner) SteerTurn(string) (bool, bool)  { return r.live, r.bg }

// TestG249BusyForkRoute: a send to the busy personal main conversation is
// the fork's in Go; a sourced send and one the fork declines are steers;
// the fork's fallback, the kill switch and no fork hook are Node's.
func TestG249BusyForkRoute(t *testing.T) {
	r := &g249Runner{live: true}
	var forks, steers int
	forkAns := struct {
		forked bool
		why    string
	}{true, ""}
	s := &Service{ctl: &Controls{Runner: r, PersonalMain: func(context.Context) (string, bool) { return "main", true }}}
	s.SteerSave = func(context.Context, string, json.RawMessage, json.RawMessage, func(context.Context, string, any) error, func(string, string, string)) (*jsonx.Object, *jsonx.Object, bool, string) {
		steers++
		return nil, nil, false, "stub"
	}
	s.BusyFork = func(_ context.Context, threadID string, um, _ json.RawMessage, _ func(context.Context, string, any) error, _ func(string, string, string), requeue func(string, *jsonx.Object)) (bool, string) {
		forks++
		if threadID != "main" || string(um) != `{"role":"user","parts":[{"type":"text","text":"hi"}]}` || requeue == nil {
			t.Errorf("fork of %s %s", threadID, um)
		}
		return forkAns.forked, forkAns.why
	}
	frame := func(raw string) *clientFrame {
		var f clientFrame
		if err := json.Unmarshal([]byte(raw), &f); err != nil {
			t.Fatal(err)
		}
		return &f
	}
	send := frame(`{"type":"generate_response","data":{"threadId":"main","userMessage":{"role":"user","parts":[{"type":"text","text":"hi"}]}}}`)
	check := func(name string, f *clientFrame, served bool, why string, nForks, nSteers int) {
		t.Helper()
		forks, steers = 0, 0
		gotServed, gotWhy := s.serveSteerInGo(f, "turn1")
		if gotServed != served || gotWhy != why || forks != nForks || steers != nSteers {
			t.Errorf("%s: served %v why %q forks %d steers %d", name, gotServed, gotWhy, forks, steers)
		}
	}
	check("forked", send, true, "", 1, 0)
	forkAns.forked, forkAns.why = false, ""
	check("declined: a steer", send, false, "stub", 1, 1)
	forkAns.why = "voice note"
	check("Node forks", send, false, "personal-main", 1, 0)
	forkAns.forked, forkAns.why = true, ""
	check("sourced: a steer", frame(`{"type":"generate_response","data":{"threadId":"main","source":"cron","userMessage":{"role":"user","parts":[{"type":"text","text":"hi"}]}}}`), false, "stub", 0, 1)
	check("another thread", frame(`{"type":"generate_response","data":{"threadId":"other","userMessage":{}}}`), false, "stub", 0, 1)
	r.live = false
	check("not live", send, false, "not-live", 0, 0)
	r.live, r.bg = true, true
	forkAns.forked = false
	check("declined on a background resume", send, false, "bg-resume", 1, 0)
	r.bg = false
	t.Setenv("ALMA_NODE_PERSONAL_BUSY", "1")
	check("kill switch", send, false, "personal-main", 0, 0)
	t.Setenv("ALMA_NODE_PERSONAL_BUSY", "")
	s.BusyFork = nil
	check("no fork hook", send, false, "personal-main", 0, 0)
}
