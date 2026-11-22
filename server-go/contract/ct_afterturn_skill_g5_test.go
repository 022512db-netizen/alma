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
// logs; a turn that passes is analyzed in Go too since G12 (it goes to
// Node's own analyzeAndExtractSkill over after-turn-node 'skill' under
// ALMA_NODE_GEN_SKILLS=1). Each turn calls Bash the given number of times
// in one step, so the gate counts real AI SDK 5 tool-Bash parts: below the
// minimum, then the first analysis, then a turn the re-analysis backoff
// skips (fewer new calls than the last analysis' count), then a second
// analysis. The golden keeps the analysis requests' user prompts, the
// skill_extraction_progress frames and the stored metadata.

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
	var tags []string
	// run sends one turn on tid whose first step calls Bash calls times;
	// skip is the gate's log line when the turn is not analyzed.
	run := func(name, tid string, calls int, skip string) []string {
		tag := uniq("ct-g5k")
		tags = append(tags, tag)
		current.Store(tag)
		live := func() bool { return current.Load() == tag }
		other := func(r *mockllm.Request) bool {
			return isSkillReq(tag)(r) || isSuggestionsReq(tag)(r) || isTitleReq(tag)(r)
		}
		llm.On(func(r *mockllm.Request) bool { return live() && isSkillReq(tag)(r) },
			mockllm.Reply{Text: "```json\n{\"worthy\": false, \"skillName\": \"\", \"skillDescription\": \"\", \"reasoning\": \"plain chat\", \"existingSkillToUpdate\": null}\n```"})
		llm.On(func(r *mockllm.Request) bool { return live() && isSuggestionsReq(tag)(r) }, mockllm.Reply{Text: `{"suggestions": []}`})
		var toolCalls []mockllm.ToolCall
		for i := 1; i <= calls; i++ {
			toolCalls = append(toolCalls, mockllm.ToolCall{
				ID:   "call_" + strings.ReplaceAll(tag, "-", "_") + "_" + itoa(i),
				Name: "Bash",
				Args: `{"command":"echo ` + tag + `-` + itoa(i) + `","description":"contract test"}`,
			})
		}
		first := "call_" + strings.ReplaceAll(tag, "-", "_") + "_1"
		llm.On(func(r *mockllm.Request) bool {
			return live() && r.Stream && strings.Contains(r.LastUserText(), tag) && !other(r) && !r.HasToolResult(first)
		}, mockllm.Reply{ToolCalls: toolCalls})
		llm.On(func(r *mockllm.Request) bool {
			return live() && bytes.Contains(r.Body, []byte(tag)) && !other(r)
		}, mockllm.Reply{Text: "Done " + tag})
		from := b25LogLen(t)
		mark := ws.mark()
		titleTurn(t, c, ws, model, tid, "run the steps for "+tag)

		// The turn's assistant row: the one whose parts carry its Bash calls.
		var stored sql.NullString
		query := func() {
			if err := db.QueryRow(`SELECT json_extract(metadata, '$.skillExtractionAnalyzed') || '|' || json_extract(metadata, '$.skillExtractionAnalyzedAt') || '|' || json_extract(metadata, '$.skillExtractionToolCallCount') FROM chat_messages WHERE thread_id = ? AND json_extract(message, '$.role') = 'assistant' AND instr(message, ?) > 0`, tid, first).Scan(&stored); err != nil {
				t.Fatal(err)
			}
		}
		if skip == "" {
			eventually(t, 60*time.Second, "skillExtractionAnalyzed", func() bool { query(); return stored.Valid })
		} else {
			if b24HasLog(t) {
				eventually(t, 60*time.Second, skip, func() bool { return b27Count(t, from, skip) >= 1 })
			}
			time.Sleep(2 * time.Second)
			query()
		}
		norm := func(s string) string {
			for _, tg := range tags {
				s = strings.ReplaceAll(s, tg, "TAG"+itoa(indexOfTag(tags, tg)))
			}
			s = strings.ReplaceAll(s, tid, "TID")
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
			if skip == "" && g5cAfterTurnInGo() && !g12SkillsInGo() { // G12: the analysis is Go's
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
	thread := func() string {
		return str(ctThread(t, c, map[string]any{"model": model, "title": "fixed " + uniq("ct-g5k-thread")})["id"])
	}

	// Three calls, below the default minimum of 5.
	lines := run("gate", thread(), 3, "[SkillExtraction] Skipping - only 3 cumulative tool calls (min: 5)")
	ctPatchSettingsUndo(t, c, map[string]any{"skillExtraction": map[string]any{"minToolCalls": 2}})
	tid := thread()
	// 3 >= 2: the first analysis, at 3.
	lines = append(lines, run("pass", tid, 3, "")...)
	// 5 in all, 2 new: a re-analysis needs max(2, 3).
	lines = append(lines, run("backoff", tid, 2, "[SkillExtraction] Skipping - only 2 new tool calls since last analysis at 3 (need 3)")...)
	// 6 in all, 3 new: the second analysis, at 6.
	lines = append(lines, run("again", tid, 1, "")...)
	goldenCompare(t, "afterturn-skill-g5.golden.txt", lines)
}

func indexOfTag(tags []string, tag string) int {
	for i, tg := range tags {
		if tg == tag {
			return i
		}
	}
	return -1
}
