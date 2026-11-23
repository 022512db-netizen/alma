//go:build contract

package contract

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// G12: analyzeAndExtractSkill past its gate runs in Go for a Go turn
// (internal/afterturn/skillextract.go): a worthy analysis has the tool model
// write a SKILL.md, which is saved into the personal skills directory; the
// skills cache is refreshed, the stored metadata carries extractedSkill,
// message_updated and skills_refreshed go out. A second analysis naming the
// skill as existingSkillToUpdate updates it in place, with its old content
// in the generation prompt and the skill in the analysis' existing-skills
// list. Kill switch ALMA_NODE_GEN_SKILLS=1: Node's analyzeAndExtractSkill.

var skillGenPrompt = regexp.MustCompile(`Based on this conversation, [\s\S]*?Generate the complete (?:updated )?SKILL\.md content\.(?: Merge[^"]*?new\.)?`)

func g12SkillsInGo() bool {
	return g5cAfterTurnInGo() && os.Getenv("ALMA_NODE_GEN_SKILLS") != "1"
}

func isSkillGenReq(tag string) func(*mockllm.Request) bool {
	return func(r *mockllm.Request) bool {
		return bytes.Contains(r.Body, []byte("You are a skill author.")) && bytes.Contains(r.Body, []byte(tag))
	}
}

func TestCtAfterTurnSkillSaveG12(t *testing.T) {
	c := newClient(t)
	ctSkillsCleanup(t, c)
	db := ctDB(t)
	llm := ctLLM(t)
	model := b5Provider(t, c, llm, "openai", nil, nil)
	mcToolModel(t, c, model)
	ctPatchSettingsUndo(t, c, map[string]any{"memory": map[string]any{"enabled": false}, "skillExtraction": map[string]any{"minToolCalls": 2, "autoSave": true}})
	personal := ctPersonalSkillsPath(t, c)
	ws := wsDial(t, "/ws/threads")
	sws := wsDial(t, "/ws/skills")

	skill := uniq("ct-g12-skill")
	dir := filepath.Join(personal, skill)
	t.Cleanup(func() { os.RemoveAll(dir) })
	id := ctSkillID(dir)

	var current atomic.Value
	current.Store("")
	t.Cleanup(func() { current.Store("") })
	var tags []string
	tid := str(ctThread(t, c, map[string]any{"model": model, "title": "fixed " + uniq("ct-g12-thread")})["id"])
	norm := func(s string) string {
		for i, tg := range tags {
			s = strings.ReplaceAll(s, tg, "TAG"+itoa(i))
		}
		s = strings.ReplaceAll(s, dir, "<personal>/SKILL")
		s = strings.ReplaceAll(s, skill, "SKILL")
		s = strings.ReplaceAll(s, strings.ToUpper(skill), "SKILLUPPER")
		s = strings.ReplaceAll(s, id, "SKILLID")
		s = strings.ReplaceAll(s, tid, "TID")
		return b22TS.ReplaceAllString(s, "<ts>")
	}

	run := func(name string, calls int, analysis, content string) []string {
		tag := uniq("ct-g12")
		tags = append(tags, tag)
		current.Store(tag)
		live := func() bool { return current.Load() == tag }
		other := func(r *mockllm.Request) bool {
			return isSkillReq(tag)(r) || isSkillGenReq(tag)(r) || isSuggestionsReq(tag)(r) || isTitleReq(tag)(r)
		}
		llm.On(func(r *mockllm.Request) bool { return live() && isSkillReq(tag)(r) }, mockllm.Reply{Text: analysis})
		llm.On(func(r *mockllm.Request) bool { return live() && isSkillGenReq(tag)(r) }, mockllm.Reply{Text: content})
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
		mark, smark := ws.mark(), sws.mark()
		titleTurn(t, c, ws, model, tid, "run the steps for "+tag)

		var stored sql.NullString
		eventually(t, 60*time.Second, "extractedSkill", func() bool {
			if err := db.QueryRow(`SELECT json_extract(metadata, '$.skillExtractionAnalyzed') || '|' || json_extract(metadata, '$.skillExtractionAnalyzedAt') || '|' || json_extract(metadata, '$.skillExtractionToolCallCount') || '|' || json(json_extract(metadata, '$.extractedSkill')) FROM chat_messages WHERE thread_id = ? AND json_extract(message, '$.role') = 'assistant' AND instr(message, ?) > 0`, tid, first).Scan(&stored); err != nil {
				t.Fatal(err)
			}
			return stored.Valid
		})
		var refreshed map[string]any
		eventually(t, 30*time.Second, "skills_refreshed", func() bool {
			for _, m := range sws.since(smark) {
				if m["type"] == "skills_refreshed" && ctFindSkill(m["data"], id) != nil {
					refreshed = m
					return true
				}
			}
			return false
		})
		if s := ctFindSkill(refreshed["data"], id); s["fullContent"] != nil || s["content"] != nil || s["path"] != dir {
			t.Errorf("%s: skills_refreshed entry %v", name, s)
		}

		var lines []string
		for _, r := range llm.Requests() {
			switch {
			case isSkillReq(tag)(&r):
				lines = append(lines, name+" analysis: "+norm(skillUserPrompt.FindString(string(r.Body))))
				// The existing skills are the cache's (whatever earlier tests
				// left): only this skill's line is checked.
				listed := bytes.Contains(r.Body, []byte(`- `+skill+`: Runs the contract steps`))
				lines = append(lines, name+" analysis lists the skill: "+map[bool]string{true: "yes", false: "no"}[listed])
			case isSkillGenReq(tag)(&r):
				lines = append(lines, name+" generation: "+norm(skillGenPrompt.FindString(string(r.Body))))
			}
		}
		for _, m := range ws.since(mark) {
			if m["type"] == "skill_extraction_progress" && dig(m, "data", "threadId") == tid {
				s := m["data"].(map[string]any)
				if str(s["messageId"]) != "" {
					s["messageId"] = "MID"
				}
				b, _ := json.Marshal(s)
				lines = append(lines, name+" progress: "+norm(string(b)))
			}
		}
		// Later after-turn writes carry it too: at least the save's own.
		eventually(t, 30*time.Second, "message_updated with extractedSkill", func() bool {
			for _, m := range ws.since(mark) {
				if m["type"] == "message_updated" && dig(m, "data", "threadId") == tid && dig(m, "data", "metadata", "extractedSkill", "action") == map[string]string{"create": "created", "update": "updated"}[name] {
					return true
				}
			}
			return false
		})
		lines = append(lines, name+" stored: "+norm(stored.String))
		md, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
		if err != nil {
			t.Fatal(err)
		}
		lines = append(lines, name+" SKILL.md: "+norm(strings.ReplaceAll(string(md), "\n", `\n`)))
		if b24HasLog(t) {
			want := 0
			if g5cAfterTurnInGo() && !g12SkillsInGo() {
				want = 1
			}
			if k := b27Count(t, from, "skill to Node (analysis)"); k != want {
				t.Errorf("%s: %d skill hand-off(s) to Node, want %d", name, k, want)
			}
		}
		return lines
	}

	lines := run("create", 3,
		"Sure:\n{\"worthy\": true, \"skillName\": \""+skill+"\", \"skillDescription\": \"Runs the contract steps\", \"reasoning\": \"a repeatable workflow\", \"existingSkillToUpdate\": null}",
		"```markdown\n---\nname: "+skill+"\ndescription: Runs the contract steps\n---\n\n# Steps\n\n1. Run Bash.\n```")
	// 6 in all, 3 new: the second analysis updates the skill.
	lines = append(lines, run("update", 3,
		"{\"worthy\": true, \"skillName\": \""+skill+"\", \"skillDescription\": \"Runs the contract steps\", \"reasoning\": \"an improvement\", \"existingSkillToUpdate\": \""+strings.ToUpper(skill)+" \"}",
		"  ---\nname: "+skill+"\ndescription: Runs the contract steps\n---\n\n# Steps\n\n1. Run Bash.\n2. Check it.\n")...)
	goldenCompare(t, "afterturn-skill-save-g12.golden.txt", lines)
}
