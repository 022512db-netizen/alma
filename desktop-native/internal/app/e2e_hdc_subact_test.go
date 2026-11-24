//go:build e2e

package app

// Two subagents at work (the fixture's p1: an Explore and a
// general-purpose Agent call, both running): each stands as its own card in
// the chat with its kind, its task and its latest step; the pill says how
// many in words; its list gives each one's latest step too.

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

func hdcFakeSubagentSteps(r *http.Request) any {
	tool := func(id, name, summary string, done bool) map[string]any {
		return map[string]any{"id": id, "kind": "tool", "time": "2026-11-02T10:00:20Z",
			"tool": map[string]any{"id": id, "name": name, "summary": summary, "input": map[string]any{}, "done": done}}
	}
	items := []any{map[string]any{"id": "su", "kind": "user", "text": "Go", "time": "2026-11-02T10:00:14Z"}}
	switch r.URL.Query().Get("tool") {
	case "t4":
		items = append(items, tool("s1", "Glob", "src/**/*.tsx", true), tool("s2", "Grep", "thread_generating", false))
	case "t5":
		items = append(items, tool("s3", "Bash", "pnpm vitest threadStateLedger", false))
	}
	if !strings.Contains(r.URL.RawQuery, "limit=8") && !strings.Contains(r.URL.RawQuery, "limit=400") {
		return map[string]any{"error": map[string]any{"code": "bad_limit"}}
	}
	return map[string]any{"page": map[string]any{"items": items, "start": 0, "end": len(items)}, "agent": map[string]any{"finished": false}}
}

func testE2EHdcSubagentActivity(t *testing.T, dark bool, lang string) {
	name := lang + map[bool]string{false: "-light", true: "-dark"}[dark]
	i18n.SetLanguage(lang)
	t.Cleanup(func() { i18n.SetLanguage("en") })
	hdcFakeSubagent = hdcFakeSubagentSteps
	t.Cleanup(func() { hdcFakeSubagent = nil })
	e := hdcE2ESetup(t, dark)
	tt := e.tt
	e.until(t, "subagent steps", func() bool {
		return tt.HasText("Grep thread_generating") && tt.HasText("Bash pnpm vitest threadStateLedger")
	})
	tt.Move(640, 5)
	e.idle(900 * time.Millisecond)
	shot(t, tt, "subact-chat-"+name)
	for _, s := range []string{"Explore", "Check other listeners", "general-purpose", "Run the ledger tests"} {
		if !tt.HasText(s) {
			t.Errorf("no %q on a subagent card; texts: %s", s, strings.Join(tt.Texts(), " | "))
		}
	}
	noun := hdcPlural("herdr.subagent.noun", "subagent", "subagents", 2)
	if !tt.HasText(noun) {
		t.Errorf("the pill says no %q; texts: %s", noun, strings.Join(tt.Texts(), " | "))
	}
	r := e.find(t, noun)
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	e.idle(900 * time.Millisecond)
	shot(t, tt, "subact-list-"+name)
	if !tt.HasText("Explore · Grep thread_generating") || !tt.HasText("general-purpose · Bash pnpm vitest threadStateLedger") {
		t.Errorf("the list rows show no latest step; texts: %s", strings.Join(tt.Texts(), " | "))
	}
}

func TestE2EHdcSubagentActivity(t *testing.T)     { testE2EHdcSubagentActivity(t, false, "en") }
func TestE2EHdcSubagentActivityDark(t *testing.T) { testE2EHdcSubagentActivity(t, true, "en") }
func TestE2EHdcSubagentActivityZh(t *testing.T)   { testE2EHdcSubagentActivity(t, false, "zh") }
