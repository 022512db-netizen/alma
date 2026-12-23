//go:build contract

package contract

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// Request build R7b3: a Go turn's prompt body (the base prompt, the guide,
// the skills, the channel text, the project card and the references) is
// asked of Go in one turn_prompt frame on the bridge socket instead of one
// Node→Go HTTP call each. Three turns on a project thread (a card, a run
// configuration and a pinned thread; auto skills; @-mentions of a message
// and a snippet): no channel, a telegram-group turn and a discord turn. For
// each, the system prompt from the ToolSearch guide to the end of
// <project_card> (the guide, <available_skills>, the channel text,
// <project_card>) and what rides with the user messages (the picked skills,
// the references) are the same in node and go modes (contract/testdata/r7b-prompt.golden.txt, recorded in node mode).
func TestCtTurnPromptBody(t *testing.T) {
	c := newClient(t)
	ctSkillsCleanup(t, c)
	ctActivityOff(t, c)
	llm := ctLLM(t)
	model := b5Provider(t, c, llm, "openai", nil, nil)
	mcToolModel(t, c, model)
	tag := uniq("ct-r7bp")
	root := ctPersonalSkillsPath(t, c)
	pick, always := uniq("ct-r7bp-pick"), uniq("ct-r7bp-always")
	pickID := ctSkillID(ctWriteSkill(t, root, pick, ctSkillMD(pick, "Picked "+tag, "", "\n# Body\n")))
	alwaysID := ctSkillID(ctWriteSkill(t, root, always, ctSkillMD(always, "Always "+tag, "always-inject: true\nallowed-tools:\n  - WebFetch\n", "\n# Body\n")))
	c.post("/api/skills/refresh", map[string]any{}).Want(200)
	llm.On(func(r *mockllm.Request) bool {
		return bytes.Contains(r.Body, []byte("skill selection assistant")) && bytes.Contains(r.Body, []byte("use "+tag))
	}, mockllm.Reply{Text: `{"skillIds":["` + pick + `"],"reasoning":"named"}`})
	llm.On(func(r *mockllm.Request) bool {
		return r.Stream && strings.Contains(r.LastUserText(), "seed "+tag)
	}, mockllm.Reply{Text: "Seed reply " + tag})
	llm.On(func(r *mockllm.Request) bool {
		return r.Stream && !strings.Contains(r.LastUserText(), "seed "+tag) && strings.Contains(r.LastUserText(), tag)
	}, mockllm.Reply{Text: "done " + tag})

	dir := ctTempDir(t)
	w := ctWorkspace(t, c, dir)
	wid, wname := str(w["id"]), str(w["name"])
	p := "/api/workspaces/" + esc(wid)
	c.put(p+"/project-card", map[string]any{
		"brief":  "Brief " + tag,
		"focus":  "Focus " + tag,
		"resume": []any{map[string]any{"uri": "alma://thread/ct-r7bp-gone", "label": "Start", "note": "here"}},
	}).Want(200)
	c.put(p+"/project-config", map[string]any{
		"preferredAgents":     []any{"codex"},
		"completionTemplates": []any{map[string]any{"name": "ship", "condition": "released"}},
	}).Want(200)

	ws := wsDial(t, "/ws/threads")
	turn := func(tid, text, source string) {
		t.Helper()
		mark := ws.mark()
		data := map[string]any{
			"threadId": tid, "model": model, "enabledMCPServerIds": []string{},
			"userMessage": map[string]any{"role": "user", "parts": []any{map[string]any{"type": "text", "text": text}}},
		}
		if source != "" {
			data["source"] = source
		}
		ws.send(map[string]any{"type": "generate_response", "data": data})
		if evs := turnEvents(t, ws, mark, tid); indexOf(evs, 0, isType("generation_completed")) < 0 {
			t.Fatalf("turn %q did not complete; types %v", text, evTypes(evs))
		}
	}

	src := str(ctThread(t, c, map[string]any{"model": model, "workspaceId": wid})["id"])
	turn(src, "seed "+tag, "")
	th := c.get("/api/threads/" + esc(src)).Want(200).Obj()
	title := str(th["title"])
	slot := ""
	for _, m := range th["messages"].([]any) {
		if dig(m, "message", "role") == "assistant" {
			slot = str(dig(m, "metadata", "slotId"))
		}
	}
	if slot == "" {
		t.Fatalf("no assistant slot in %v", th)
	}
	sn := c.post("/api/refs/snippets", map[string]any{"threadId": src, "text": "Seed reply"}).Want(200).Obj()
	sid := str(sn["id"])
	t.Cleanup(func() { c.del("/api/refs/snippets/" + esc(sid)) })
	c.put(p+"/pinned-references", map[string]any{
		"pins": []any{map[string]any{"uri": "alma://thread/" + src, "label": "Src"}},
	}).Want(200)

	tid := str(ctThread(t, c, map[string]any{"model": model, "workspaceId": wid})["id"])
	n := newB22Norm()
	n.add(tag, "<tag>")
	n.add(pick, "<pick>")
	n.add(always, "<always>")
	n.add(pickID, "<pickId>")
	n.add(alwaysID, "<alwaysId>")
	n.add(root, "<personal>")
	n.add(src, "<src>")
	n.add(tid, "<thread>")
	n.add(slot, "<slot>")
	n.add(sid, "<snippet>")
	n.add(wid, "<workspace>")
	n.add(str(w["path"]), "<path>")
	n.add(dir, "<dir>")
	if title != "" {
		n.add(title, "<title>")
	}
	n.add(wname, "<wname>")
	n.add(model, "<model>")
	lastActive := regexp.MustCompile(`last active [^.\n]*`)

	msgURI := "alma://thread/" + src + "/message/" + slot
	var lines []string
	for i, tc := range []struct{ text, source string }{
		{"use " + tag + " @[M](" + msgURI + ") and @[S](alma://snippet/" + sid + ")", ""},
		{"tg " + tag + " @[M](" + msgURI + ")", "telegram-group"},
		{"dc " + tag, "discord"},
	} {
		label := "turn" + itoa(i+1)
		turn(tid, tc.text, tc.source)
		var req *mockllm.Request
		for _, k := range []mockllm.Kind{mockllm.KindResponses, mockllm.KindChat} {
			reqs := llm.RequestsOf(k)
			for j := range reqs {
				if reqs[j].Stream && strings.Contains(reqs[j].LastUserText(), tc.text) {
					req = &reqs[j]
				}
			}
		}
		if req == nil {
			t.Fatalf("%s: no turn request", label)
		}
		system := ""
		for _, s := range r7bStrings(req.JSON) {
			if strings.Contains(s, "<project_card") {
				system = s
			}
		}
		if system == "" {
			t.Fatalf("%s: no system prompt with the project card", label)
		}
		system = lastActive.ReplaceAllString(n.str(system), "last active <t>")
		from := strings.Index(system, "\nTOOL DISCOVERY - ")
		end := strings.Index(system, "</project_card>")
		if from < 0 || end < from {
			t.Fatalf("%s: no guide or project card (guide at %d, card end at %d)", label, from, end)
		}
		seg := system[from : end+len("</project_card>")]
		if strings.Contains(system, "<referenced_objects>\n") {
			t.Errorf("%s: references in the system prompt", label)
		}
		// The channel's directory part rides in the dynamic context.
		groups := strings.Contains(string(req.Body), "TELEGRAM GROUPS")
		lines = append(lines, label+" telegram groups in the request "+map[bool]string{true: "yes", false: "no"}[groups])
		sum := sha256.Sum256([]byte(seg))
		lines = append(lines, label+" segment "+hex.EncodeToString(sum[:8])+" length "+itoa(len(seg)))
		for _, m := range []string{"<available_skills>\n", "</available_skills>", "<project_card ", "</project_card>"} {
			lines = append(lines, "  "+strings.TrimSpace(m)+" +"+itoa(strings.Index(seg, m)))
		}
		for _, part := range strings.Split(seg, "\n") {
			lines = append(lines, "  | "+part)
		}
		// The picks and the references ride with the user messages, each said
		// again only once it changes.
		k := 0
		for _, s := range r7bStrings(req.JSON) {
			if strings.Contains(s, "<project_card") {
				continue
			}
			secs := r7bOnceRe.FindAllString(lastActive.ReplaceAllString(n.str(s), "last active <t>"), -1)
			if len(secs) == 0 {
				continue
			}
			k++
			for _, sec := range secs {
				lines = append(lines, label+" context "+itoa(k))
				for _, part := range strings.Split(sec, "\n") {
					lines = append(lines, "  | "+part)
				}
			}
		}
		if os.Getenv("R7B_DUMP") != "" {
			t.Logf("%s segment:\n%s", label, seg)
		}
	}
	goldenCompare(t, "r7b-prompt.golden.txt", lines)

	// G7a: Go composed each turn's head of the system prompt and Node found
	// it the same as its own (go mode); no head anywhere else.
	if !b24HasLog(t) {
		return
	}
	if g7PrepareInGo() {
		b27Lines(t, 0, 3, "[GoPrepare] thread "+tid+": head agrees with Go")
	} else if got := b27Count(t, 0, "[GoPrepare] thread "+tid+": head agrees"); got != 0 {
		t.Errorf("mode %s: %d head(s) composed in Go", ctServer(), got)
	}
	if got := b27Count(t, 0, "[GoTurnTools] guide disagrees"); got != 0 && g7PrepareInGo() {
		t.Errorf("mode %s: %d guide(s) disagreed with the catalog", ctServer(), got)
	}
	// G7 step 2: Go priced each turn's tool definitions (the built-in
	// token table) as Node's compactOverheadForWire did.
	if g7ToolsInGo() {
		b27Lines(t, 0, 3, "[GoPrepare] thread "+tid+": tool overhead agrees with Go")
	} else if got := b27Count(t, 0, "[GoPrepare] thread "+tid+": tool overhead"); got != 0 {
		t.Errorf("mode %s: %d tool overhead(s) priced in Go", ctServer(), got)
	}
	// G7 step 3: Go built the rest of each turn's request (the messages,
	// the system tail, the tool list, the provider options' inputs) and it
	// was the same as Node's.
	// G7 step 4.2: and begin's stream settings and safety modes.
	// 4.2c-f: the used memories, skill ids, tool keys and the finalize
	// window's selections; autoCompactSettings, contextWindow, insertOptions
	// and maxOutputTokensInGo. 4.2g: the turn contexts and the
	// AttemptCompletion request.
	for _, part := range []string{"messages", "system tail", "tools", "provider options", "stream settings", "safety modes",
		"used memories", "skill ids", "tool keys", "selections", "auto compact", "context window", "insert options", "max output request",
		"turn contexts", "attempt completion"} {
		if g7PrepareInGo() {
			b27Lines(t, 0, 3, "[GoPrepare] thread "+tid+": "+part+" agrees with Go")
		} else if got := b27Count(t, 0, "[GoPrepare] thread "+tid+": "+part+" "); got != 0 {
			t.Errorf("mode %s: %d %s line(s) from Go", ctServer(), got, part)
		}
	}
	// G7 step 5: the finish read the prepared request from Go's turn state.
	if g7PrepareInGo() {
		b27Lines(t, 0, 1, "[GoPrepare] thread "+tid+": finish state agrees with Go")
	} else if got := b27Count(t, 0, "finish state agrees"); got != 0 {
		t.Errorf("mode %s: %d finish state line(s) from Go", ctServer(), got)
	}
	if got := b27Count(t, 0, "[GoPrepare] mismatch"); got != 0 {
		t.Errorf("mode %s: %d [GoPrepare] mismatch line(s)", ctServer(), got)
	}
	// G7 (d) step 1: Go's composed turn_run agrees with Node's key by key.
	if g7PrepareInGo() && os.Getenv("ALMA_NODE_GEN_COMPOSE") != "1" {
		b27Lines(t, 0, 1, "[GoCompose] thread "+tid+": ")
	}
	if got := b27Count(t, 0, "[GoCompose] mismatch"); got != 0 {
		t.Errorf("mode %s: %d [GoCompose] mismatch line(s)", ctServer(), got)
	}
}

// g7ToolsInGo: Go prices a turn's tool definitions (G7 step 2).
func g7ToolsInGo() bool {
	for _, k := range []string{"ALMA_NODE_GEN_PREPARE", "ALMA_NODE_GEN_OWNER", "ALMA_NODE_GEN_REGISTRY"} {
		if os.Getenv(k) == "1" {
			return false
		}
	}
	return b24Turns()
}

// g7PrepareInGo: Go works out prepare pieces (G7) and Node asks for the
// prompt body in a frame (R7b3).
func g7PrepareInGo() bool {
	for _, k := range []string{"ALMA_NODE_GEN_PREPARE", "ALMA_NODE_GEN_PROMPT_BODY", "ALMA_NODE_GEN_OWNER", "ALMA_NODE_GEN_REGISTRY"} {
		if os.Getenv(k) == "1" {
			return false
		}
	}
	return b24Turns()
}
