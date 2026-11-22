//go:build contract

package contract

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// G5c-4: finalizeTurn's analyzeAndExtractSkill. Its gate runs in Go for a
// Go turn (internal/afterturn/skill.go): a turn below minToolCalls only
// logs; a turn that passes goes to Node's own analyzeAndExtractSkill over
// after-turn-node 'skill'. The golden keeps the analysis request's user
// prompt, the skill_extraction_progress frames and the stored metadata.

var skillUserPrompt = regexp.MustCompile(`The following conversation involved [\s\S]*?Respond with JSON only\.`)

func isSkillReq(tag string) func(*mockllm.Request) bool {
	return func(r *mockllm.Request) bool {
		return bytes.Contains(r.Body, []byte("You are a skill extraction analyst")) && bytes.Contains(r.Body, []byte(tag))
	}
}

func TestCtAfterTurnSkillG5(t *testing.T) {
	c := newClient(t)
	db := ctDB(t)
	llm := ctLLM(t)
	model := b5Provider(t, c, llm, "openai", nil, nil)
	mcToolModel(t, c, model)
	ctPatchSettingsUndo(t, c, map[string]any{"memory": map[string]any{"enabled": false}})
	ws := wsDial(t, "/ws/threads")

	var current atomic.Value
	current.Store("")
	t.Cleanup(func() { current.Store("") })
	run := func(name string, pass bool) []string {
		tag := uniq("ct-g5k")
		current.Store(tag)
		live := func() bool { return current.Load() == tag }
		tid := str(ctThread(t, c, map[string]any{"model": model, "title": "fixed " + tag})["id"])
		llm.On(func(r *mockllm.Request) bool { return live() && isSkillReq(tag)(r) },
			mockllm.Reply{Text: "```json\n{\"worthy\": false, \"skillName\": \"\", \"skillDescription\": \"\", \"reasoning\": \"plain chat\", \"existingSkillToUpdate\": null}\n```"})
		llm.On(func(r *mockllm.Request) bool { return live() && isSuggestionsReq(tag)(r) }, mockllm.Reply{Text: `{"suggestions": []}`})
		llm.On(func(r *mockllm.Request) bool {
			return live() && bytes.Contains(r.Body, []byte(tag)) && !isSkillReq(tag)(r) && !isSuggestionsReq(tag)(r) && !isTitleReq(tag)(r)
		}, mockllm.Reply{Text: "Done " + tag})
		from := b25LogLen(t)
		mark := ws.mark()
		titleTurn(t, c, ws, model, tid, "run the steps for "+tag)

		var stored sql.NullString
		query := func() {
			if err := db.QueryRow(`SELECT json_extract(metadata, '$.skillExtractionAnalyzed') || '|' || json_extract(metadata, '$.skillExtractionAnalyzedAt') || '|' || json_extract(metadata, '$.skillExtractionToolCallCount') FROM chat_messages WHERE thread_id = ? AND json_extract(message, '$.role') = 'assistant'`, tid).Scan(&stored); err != nil {
				t.Fatal(err)
			}
		}
		if pass {
			eventually(t, 60*time.Second, "skillExtractionAnalyzed", func() bool { query(); return stored.Valid })
		} else {
			needle := "[SkillExtraction] Skipping - only 0 cumulative tool calls (min: 5)"
			if b24HasLog(t) {
				eventually(t, 60*time.Second, needle, func() bool { return b27Count(t, from, needle) >= 1 })
			}
			time.Sleep(2 * time.Second)
			query()
		}
		norm := func(s string) string {
			s = strings.ReplaceAll(strings.ReplaceAll(s, tag, "TAG"), tid, "TID")
			return b22TS.ReplaceAllString(s, "<ts>")
		}
		var lines []string
		var reqs []mockllm.Request
		for _, r := range llm.Requests() {
			if isSkillReq(tag)(&r) {
				reqs = append(reqs, r)
			}
		}
		lines = append(lines, name+" requests: "+itoa(len(reqs)))
		for _, r := range reqs {
			// The system prompt lists the installed skills (skillsManager's
			// cache, whatever earlier tests left): the user prompt is kept.
			lines = append(lines, name+" request: "+r.Method+" "+r.Path+" "+norm(skillUserPrompt.FindString(string(r.Body))))
		}
		var mid string
		for _, m := range ws.since(mark) {
			if m["type"] == "skill_extraction_progress" && dig(m, "data", "threadId") == tid {
				mid = str(dig(m, "data", "messageId"))
				b, _ := json.Marshal(m["data"])
				s := string(b)
				if mid != "" {
					s = strings.ReplaceAll(s, mid, "MID")
				}
				lines = append(lines, name+" progress: "+norm(s))
			}
		}
		lines = append(lines, name+" stored: "+norm(stored.String))
		if b24HasLog(t) {
			want := 0
			if pass && g5cAfterTurnInGo() {
				want = 1
			}
			if k := b27Count(t, from, "skill to Node (analysis)"); k != want {
				t.Errorf("%s: %d skill hand-off(s) to Node, want %d", name, k, want)
			}
			if k := b27Count(t, from, "[turn-finish] thread "+tid+": ", "endResources, skill run in Go"); g5cAfterTurnInGo() != (k == 1) {
				t.Errorf("%s: %d skill step(s) run in Go (in Go: %v)", name, k, g5cAfterTurnInGo())
			}
		}
		return lines
	}

	lines := run("gate", false)
	ctPatchSettingsUndo(t, c, map[string]any{"skillExtraction": map[string]any{"minToolCalls": 0}})
	lines = append(lines, run("pass", true)...)
	goldenCompare(t, "afterturn-skill-g5.golden.txt", lines)
}
