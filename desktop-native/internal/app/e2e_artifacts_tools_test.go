//go:build e2e

package app

// The dock's Tools, Browser and Mentions tabs against a sandboxed server,
// seeded as tools-ref.mjs seeds the Electron references.

import (
	"encoding/json"
	"testing"
	"time"
)

func TestE2EArtifactsTools(t *testing.T) {
	time.Local = time.UTC // the references run with timezoneId UTC
	for _, dark := range []bool{false, true} {
		t.Run(artScheme(dark), func(t *testing.T) {
			e := artE2ESetup(t, dark)
			a, tt := e.a, e.tt
			name := func(n string) string { return "art-" + artScheme(dark) + "-" + n }
			s := a.artS()
			e.wait(t, "workspace bound", func() bool { return a.artReady() })
			// The runner installs the br-sample plugin in every sandbox; the
			// references have none, so its "BR ready" item stays off the bar.
			qwPlSetStatusBar(nil)
			a.artSetTab(artTabTools)
			a.artSetOpen(true)
			tt.Move(300, 500)
			e.idle(1500 * time.Millisecond)
			shot(t, tt, name("a10-tools"))

			const t0 = int64(1790848800000) // 2026-10-01 10:00:00 UTC
			// The references' workspace path: the input is only displayed, so
			// using it keeps the wrapped text the same as theirs.
			const refWS = "/var/folders/fr/rxnx3cqj3rz8xcdddyckcx_00000gn/T/artws-BddPZf"
			parts := []any{
				map[string]any{"type": "tool-Read", "toolCallId": "call_read_1", "state": "output-available", "input": map[string]any{"file_path": refWS + "/src/main.ts"}, "output": "ok", "startedAt": t0, "durationMs": 240},
				map[string]any{"type": "tool-Bash", "toolCallId": "call_bash_2", "state": "output-error", "input": map[string]any{"command": "pnpmx build"}, "errorText": "zsh: command not found: pnpmx", "startedAt": t0 + 5000, "durationMs": 3400},
				map[string]any{"type": "dynamic-tool", "toolName": "mcp__fs__list", "toolCallId": "call_dyn_3", "state": "output-available", "input": map[string]any{"dir": "src"}, "output": []any{}, "startedAt": t0 + 9000, "durationMs": 65000},
				map[string]any{"type": "tool-Write", "toolCallId": "call_write_4", "state": "input-available", "input": json.RawMessage(`{"file_path":"src/new.ts","content":"export const n = 1;"}`), "startedAt": t0 + 80000},
			}
			artPostJSON(t, e.base, "/api/threads/"+e.id+"/inject-test-message", map[string]any{"role": "user", "parts": []any{map[string]any{"type": "text", "text": "Run the tools"}}}, nil)
			artPostJSON(t, e.base, "/api/threads/"+e.id+"/inject-test-message", map[string]any{"role": "assistant", "parts": parts}, nil)
			// The dev inject route's broadcast is not applied live here: refetch
			// through the ledger, as an entry fetch would.
			a.fetchThread(e.id)
			a.artRefreshBadges() // the references' 10s badge poll has seen the Write
			e.wait(t, "tool parts", func() bool {
				ts := a.states[e.id]
				return ts != nil && ts.data != nil && len(artToolRuns(ts.data.Messages)) == 4
			})
			// The diff tab's '1' badge: the file-writes poll answers async.
			e.wait(t, "diff badge", func() bool { return len(s.fileWrites) == 1 })
			// The context ring: GET /context-usage answers async too.
			e.wait(t, "context usage", func() bool { return a.ctxUsage[e.id] != nil })
			// The runner installs the br-sample plugin in every sandbox; the
			// references have none, so its "BR ready" item stays off the bar.
			qwPlSetStatusBar(nil)
			e.idle(1200 * time.Millisecond)
			shot(t, tt, name("t1-tools"))
			// The dock's pin and close ghost buttons, hovered.
			tt.Move(1236, 19)
			e.idle(500 * time.Millisecond)
			shot(t, tt, name("t1b-pin-hover"))
			tt.Move(1259, 19)
			e.idle(500 * time.Millisecond)
			shot(t, tt, name("t1c-close-hover"))
			tt.Move(300, 500)

			a.artSetTab(artTabPreview)
			e.idle(1200 * time.Millisecond)
			shot(t, tt, name("t2-browser"))

			a.artMentionArm(true)
			if !s.mentionsVisible {
				t.Fatal("arming did not show the Mentions tab")
			}
			a.artSetTab(artTabMentions)
			e.idle(1200 * time.Millisecond)
			shot(t, tt, name("t4-mentions-page"))

			a.artMentionArm(false)
			// p2: the token goes into the composer, as the ref's drop does;
			// the composer mirrors it into the Mentions tab.
			a.cmpRefInsertExternal(a.current, "Read", "alma://tool/"+e.id+"/call_read_1", true)
			e.wait(t, "mention resolved", func() bool { return s.ment.resolved != nil && !s.ment.loading })
			e.idle(1200 * time.Millisecond)
			shot(t, tt, name("t6-mentions-tab"))
			tt.Move(892, 52)
			e.idle(800 * time.Millisecond)
			shot(t, tt, name("t7-mentions-tab-hover"))

			a.draft[a.current] = "" // p2: removing the token from the draft
			e.idle(300 * time.Millisecond)
			if s.mentionsVisible {
				t.Fatal("removing the token kept the Mentions tab")
			}
		})
	}
}
