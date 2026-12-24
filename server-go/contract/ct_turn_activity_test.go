//go:build contract

package contract

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(turnactivity): the activity-recorder context a turn carries
// (Go's activity.ServeTurnContext in go mode, prepareTurnRequest's block in
// node mode): a greeting gets the recent-activity digest and the
// personalization hint in front of the user message, every turn with the
// recorder on gets the capability hint in the system prompt, and a recorder
// switched off, or never switched on, gets neither. Sessions are seeded a few minutes before now,
// so a run within three minutes after local midnight sees no "today". The
// golden is recorded in node mode:
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestTurnActivity sh server-go/scripts/contract.sh node
//	CT_RUN=TestTurnActivity sh server-go/scripts/contract.sh go
//	ALMA_NODE_TURN_ACTIVITY=1 CT_RUN=TestTurnActivity sh server-go/scripts/contract.sh go
func TestTurnActivity(t *testing.T) {
	c := newClient(t)
	arConfig(t, c) // creates the store; restores the config after
	c.put("/api/activity-recorder/config", map[string]any{"enabled": true}).Want(200)
	llm := ctLLM(t)
	db := ctDB(t)
	open, done := uniq("ct-tact-open"), uniq("ct-tact-done")
	t.Cleanup(func() {
		for _, s := range []string{open, done} {
			db.Exec(`DELETE FROM activity_sessions WHERE id = ?`, s)
		}
	})
	now := time.Now().UnixMilli()
	ctExec(t, db, `INSERT INTO activity_sessions (id, started_at, ended_at, duration_ms, app_names, event_count, snapshot_count, analysis_status, analysis_title, analysis_description, created_at, updated_at)
		VALUES (?, ?, NULL, NULL, '["CtXcode","CtSafari"]', 7, 3, 'pending', NULL, NULL, 1, 1),
		       (?, ?, ?, 120000, '["CtCode"]', 2, 1, 'analyzed', 'Ported the ct parser', 'Moved  the parser
	to Go   and wrote tests', 1, 1)`,
		open, now-2*60000, done, now-3*60000, now-60000)

	model := b5Provider(t, c, llm, "custom", map[string]any{"apiFormat": "openai-chat"}, nil)
	section := func(s, from, to string) string {
		i := strings.Index(s, from)
		if i < 0 {
			return "none"
		}
		j := strings.Index(s[i:], to)
		if j < 0 {
			return strconv.Quote(s[i:])
		}
		return strconv.Quote(s[i : i+j+len(to)])
	}
	var lines []string
	for _, leg := range []struct {
		label, text string
		enabled     any // the switch as stored; nil: never chosen
	}{
		{"greeting", "hi!", true},
		{"greeting with suffix", "Good morning ~\n\n## Notes\nignore this", true},
		{"cjk greeting", "你好", true},
		{"question", "what did the parser change", true},
		{"greeting, recorder off", "hey", false},
		// The recorder's store is up by now; that alone says nothing.
		{"greeting, recorder never chosen", "hey", nil},
	} {
		c.put("/api/settings", map[string]any{"activityRecorder": map[string]any{"enabled": leg.enabled}}).Want(200)
		before := len(llm.RequestsOf(mockllm.KindChat))
		tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
		ws := wsDial(t, "/ws/threads")
		evs := turnEvents(t, ws, generate(t, ws, tid, model, leg.text), tid)
		if indexOf(evs, 0, isType("generation_completed")) < 0 {
			t.Fatalf("%s: turn did not complete; types %v", leg.label, evTypes(evs))
		}
		var req *mockllm.Request
		for _, r := range llm.RequestsOf(mockllm.KindChat)[before:] {
			if r.Stream {
				r := r
				req = &r
			}
		}
		if req == nil {
			t.Fatalf("%s: no generation request", leg.label)
		}
		system := ""
		msgs, _ := req.JSON["messages"].([]any)
		for _, m := range msgs {
			if mm, ok := m.(map[string]any); ok && mm["role"] == "system" {
				if parts, ok := mm["content"].([]any); ok {
					for _, part := range parts {
						if pm, ok := part.(map[string]any); ok {
							system += str(pm["text"]) + "\n"
						}
					}
				} else {
					system += str(mm["content"]) + "\n"
				}
			}
		}
		lines = append(lines,
			leg.label+" digest "+section(req.LastUserText(), "## Recent activity context", `"How can I help?" pattern.`),
			leg.label+" capability "+section(system, "## Activity Recorder (enabled)", "on every message."))
	}
	goldenCompare(t, "turn-activity.golden.txt", lines)
}
