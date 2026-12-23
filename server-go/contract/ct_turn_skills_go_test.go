//go:build contract

package contract

import (
	"bytes"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(turnskills): an auto-selection turn lists the
// always-inject skill in the system prompt's <available_skills> and the picked
// skill in one that goes with the user's message (Go's skills.ServeTurn in
// go mode, the skillsManager in node mode); a disabled pick is left out,
// and the next turn, whose analysis picks nothing, keeps the earlier pick.
func TestTurnSkills(t *testing.T) {
	c := newClient(t)
	ctSkillsCleanup(t, c)
	llm := ctLLM(t)
	model := b5Provider(t, c, llm, "openai", nil, nil)
	mcToolModel(t, c, model)
	tag := uniq("ct-tskills")
	root := ctPersonalSkillsPath(t, c)
	pick, always, off := uniq("ct-tsk-pick"), uniq("ct-tsk-always"), uniq("ct-tsk-off")
	ctWriteSkill(t, root, pick, ctSkillMD(pick, "Picked "+tag, "", "\n# Body\n"))
	ctWriteSkill(t, root, always, ctSkillMD(always, "Always "+tag, "always-inject: true\nallowed-tools:\n  - WebFetch\n", "\n# Body\n"))
	offID := ctSkillID(ctWriteSkill(t, root, off, ctSkillMD(off, "Off "+tag, "", "\n# Body\n")))
	c.post("/api/skills/refresh", map[string]any{}).Want(200)
	c.put("/api/skills/"+offID, map[string]any{"enabled": false}).Want(200)

	llm.Once(func(r *mockllm.Request) bool {
		return bytes.Contains(r.Body, []byte("skill selection assistant")) && bytes.Contains(r.Body, []byte("use it "+tag))
	}, mockllm.Reply{Text: `{"skillIds":["` + pick + `","` + off + `"],"reasoning":"named"}`})
	llm.On(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), tag) }, mockllm.Reply{Text: "done " + tag})

	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	ws := wsDial(t, "/ws/threads")
	prompt := func(text string) string {
		mark := ws.mark()
		ws.send(map[string]any{"type": "generate_response", "data": map[string]any{
			"threadId": tid, "model": model, "enabledMCPServerIds": []string{},
			"userMessage": map[string]any{"role": "user", "parts": []any{map[string]any{"type": "text", "text": text}}},
		}})
		evs := turnEvents(t, ws, mark, tid)
		if indexOf(evs, 0, isType("generation_completed")) < 0 {
			t.Fatalf("turn did not complete; types %v", evTypes(evs))
		}
		var body string
		for _, k := range []mockllm.Kind{mockllm.KindResponses, mockllm.KindChat} {
			for _, r := range llm.RequestsOf(k) {
				if r.Stream && strings.Contains(r.LastUserText(), text) {
					body = string(r.Body)
				}
			}
		}
		return strings.NewReplacer(`\n`, "\n", `\"`, `"`, `<`, "<", `>`, ">", `&`, "&").Replace(body)
	}
	check := func(turn, p string) {
		t.Helper()
		// The system prompt lists the always-inject skill, and what is picked
		// goes with the user's message, once.
		var withPick, withAlways int
		for _, sec := range r7bOnceRe.FindAllString(p, -1) {
			ip, ia := strings.Contains(sec, `- "`+pick+`": Picked `+tag), strings.Contains(sec, `- "`+always+`": Always `+tag)
			if ip && ia {
				t.Fatalf("%s: the pick and the always-inject skill in one list: %s", turn, sec)
			}
			if ip {
				withPick++
			}
			if ia {
				withAlways++
			}
		}
		if withPick != 1 || withAlways != 1 || strings.Contains(p, `- "`+off+`"`) {
			t.Fatalf("%s: picks listed %d times, always-inject %d; prompt %.4000s", turn, withPick, withAlways, p)
		}
		if !strings.Contains(p, `"WebFetch"`) {
			t.Errorf("%s: the always-inject skill's allowed tool is not offered", turn)
		}
	}
	check("first", prompt("use it "+tag))
	// The second analysis answers nothing usable: the earlier pick stays.
	llm.On(func(r *mockllm.Request) bool {
		return bytes.Contains(r.Body, []byte("skill selection assistant")) && bytes.Contains(r.Body, []byte("again "+tag))
	}, mockllm.Reply{Text: `{"skillIds":[],"reasoning":"none"}`})
	check("second", prompt("again "+tag))
}
