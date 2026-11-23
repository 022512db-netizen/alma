//go:build contract

package contract

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// Go only: with skillExtraction.autoSave off (the default) a worthy
// analysis leaves metadata.extractedSkill = {suggested, name, content, …}
// and writes nothing to the skills folder; POST
// /api/skill-suggestions/:messageId {accept:true} saves it and stores the
// saved skill, {accept:false} marks the suggestion dismissed.
func TestCtAfterTurnSkillSuggest(t *testing.T) {
	if !g12SkillsInGo() {
		t.Skip("skill suggestions are server-go's")
	}
	c := newClient(t)
	ctSkillsCleanup(t, c)
	db := ctDB(t)
	llm := ctLLM(t)
	model := b5Provider(t, c, llm, "openai", nil, nil)
	mcToolModel(t, c, model)
	ctPatchSettingsUndo(t, c, map[string]any{"memory": map[string]any{"enabled": false}, "skillExtraction": map[string]any{"minToolCalls": 2, "autoSave": false}})
	personal := ctPersonalSkillsPath(t, c)
	ws := wsDial(t, "/ws/threads")
	tid := str(ctThread(t, c, map[string]any{"model": model, "title": "fixed " + uniq("ct-sug-thread")})["id"])

	var current atomic.Value
	current.Store("")
	t.Cleanup(func() { current.Store("") })

	// turn runs one worthy turn for skill and returns its message's stored
	// id and extractedSkill.
	turn := func(skill string) (string, map[string]any) {
		tag := uniq("ct-sug")
		current.Store(tag)
		live := func() bool { return current.Load() == tag }
		other := func(r *mockllm.Request) bool {
			return isSkillReq(tag)(r) || isSkillGenReq(tag)(r) || isSuggestionsReq(tag)(r) || isTitleReq(tag)(r)
		}
		llm.On(func(r *mockllm.Request) bool { return live() && isSkillReq(tag)(r) }, mockllm.Reply{Text: `{"worthy": true, "skillName": "` + skill + `", "skillDescription": "Runs the steps", "reasoning": "repeatable", "existingSkillToUpdate": null}`})
		llm.On(func(r *mockllm.Request) bool { return live() && isSkillGenReq(tag)(r) }, mockllm.Reply{Text: "---\nname: " + skill + "\ndescription: Runs the steps\n---\n\n# Steps\n"})
		llm.On(func(r *mockllm.Request) bool { return live() && isSuggestionsReq(tag)(r) }, mockllm.Reply{Text: `{"suggestions": []}`})
		first := "call_" + strings.ReplaceAll(tag, "-", "_") + "_1"
		var calls []mockllm.ToolCall
		for i := 1; i <= 3; i++ {
			calls = append(calls, mockllm.ToolCall{ID: "call_" + strings.ReplaceAll(tag, "-", "_") + "_" + itoa(i), Name: "Bash", Args: `{"command":"echo ` + tag + `","description":"ct"}`})
		}
		llm.On(func(r *mockllm.Request) bool {
			return live() && r.Stream && strings.Contains(r.LastUserText(), tag) && !other(r) && !r.HasToolResult(first)
		}, mockllm.Reply{ToolCalls: calls})
		llm.On(func(r *mockllm.Request) bool { return live() && strings.Contains(string(r.Body), tag) && !other(r) }, mockllm.Reply{Text: "Done " + tag})
		mark := ws.mark()
		titleTurn(t, c, ws, model, tid, "run the steps for "+tag)
		var id string
		var stored sql.NullString
		eventually(t, 60*time.Second, "extractedSkill", func() bool {
			if err := db.QueryRow(`SELECT id, json(json_extract(metadata, '$.extractedSkill')) FROM chat_messages WHERE thread_id = ? AND json_extract(message, '$.role') = 'assistant' AND instr(message, ?) > 0`, tid, first).Scan(&id, &stored); err != nil {
				t.Fatal(err)
			}
			return stored.Valid
		})
		var sk map[string]any
		if err := json.Unmarshal([]byte(stored.String), &sk); err != nil {
			t.Fatal(err)
		}
		eventually(t, 30*time.Second, "suggested progress", func() bool {
			for _, m := range ws.since(mark) {
				if m["type"] == "skill_extraction_progress" && dig(m, "data", "stage") == "suggested" && dig(m, "data", "extractedSkill", "name") == skill {
					return true
				}
			}
			return false
		})
		return id, sk
	}

	skill := uniq("ct-sug-skill")
	dir := filepath.Join(personal, skill)
	t.Cleanup(func() { os.RemoveAll(dir) })
	mid, sk := turn(skill)
	if sk["suggested"] != true || sk["name"] != skill || !strings.Contains(str(sk["content"]), "# Steps") || sk["action"] != "created" {
		t.Fatalf("suggestion %v", sk)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Fatal("a suggestion was saved before it was accepted")
	}
	if r := c.post("/api/skill-suggestions/"+mid, map[string]any{"accept": true}); r.Status != 200 {
		t.Fatalf("accept: %d %s", r.Status, r.Body)
	}
	if _, err := os.Stat(filepath.Join(dir, "SKILL.md")); err != nil {
		t.Fatalf("accepted skill not saved: %v", err)
	}
	var after string
	db.QueryRow(`SELECT json(json_extract(metadata, '$.extractedSkill')) FROM chat_messages WHERE id = ?`, mid).Scan(&after)
	if !strings.Contains(after, `"path"`) || strings.Contains(after, `"suggested":true`) {
		t.Errorf("after accept: %s", after)
	}
	if r := c.post("/api/skill-suggestions/"+mid, map[string]any{"accept": true}); r.Status != 409 {
		t.Errorf("second accept: %d", r.Status)
	}

	skill2 := uniq("ct-sug-skill")
	dir2 := filepath.Join(personal, skill2)
	t.Cleanup(func() { os.RemoveAll(dir2) })
	mid2, _ := turn(skill2)
	if r := c.post("/api/skill-suggestions/"+mid2, map[string]any{"accept": false}); r.Status != 200 {
		t.Fatalf("dismiss: %d %s", r.Status, r.Body)
	}
	db.QueryRow(`SELECT json(json_extract(metadata, '$.extractedSkill')) FROM chat_messages WHERE id = ?`, mid2).Scan(&after)
	if !strings.Contains(after, `"dismissed":true`) {
		t.Errorf("after dismiss: %s", after)
	}
	if _, err := os.Stat(dir2); err == nil {
		t.Error("a dismissed suggestion was saved")
	}
}
