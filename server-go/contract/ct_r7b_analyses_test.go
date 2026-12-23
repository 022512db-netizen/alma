//go:build contract

package contract

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// Request build R7b1: a Go turn's three pre-turn analyses (auto tools, the
// memory retrieval, auto skills) are asked of Go once, on the bridge socket
// (turn_analyses), instead of one Node→Go HTTP call each; Go pushes their
// progress broadcasts itself. Two turns on one thread (the second has two
// context messages): each analysis type's progress broadcasts in order, the
// tool model's analysis requests, and what the turn's request got from them
// (its tools, the memory section, <available_skills>) are the same in node
// and go modes (contract/testdata/r7b-analyses.golden.txt, recorded in node
// mode).
func TestCtTurnAnalyses(t *testing.T) {
	c := newClient(t)
	ctSkillsCleanup(t, c)
	llm := ctLLM(t)
	model := b5Provider(t, c, llm, "openai", nil, nil)
	mcToolModel(t, c, model)
	_, embed := ctProvider(t, c, llm, "custom")
	ctPatchSettingsUndo(t, c, map[string]any{"memory": map[string]any{
		"enabled": true, "autoRetrieve": true, "autoSummarize": false, "queryRewriting": false,
		"embeddingModel": embed, "maxRetrievedMemories": 1, "similarityThreshold": -2,
	}})
	tag := uniq("ct-r7b")
	name := uniq("ct-r7bskill")
	personal := ctPersonalSkillsPath(t, c)
	id := ctSkillID(ctWriteSkill(t, personal, name, ctSkillMD(name, "Picks "+tag, "", "\n# Body\n")))
	c.post("/api/skills/refresh", map[string]any{}).Want(200)
	content := "user drinks oolong " + tag
	mem := ctMemory(t, c, map[string]any{"content": content, "metadata": map[string]any{"tags": []any{"tea"}}})

	n := newB22Norm()
	n.add(tag, "<tag>")
	n.add(name, "<skill>")
	n.add(strings.ToUpper(name), "<SKILL>")
	n.add(id, "<skillId>")
	n.add(personal, "<personal>")
	n.add(str(mem["id"]), "<memId>")
	n.add(model, "<model>")
	n.add(embed, "<embed>")

	isTools := func(r *mockllm.Request) bool {
		return bytes.Contains(r.Body, []byte("tool selection assistant")) && bytes.Contains(r.Body, []byte(tag))
	}
	isSkills := func(r *mockllm.Request) bool {
		return bytes.Contains(r.Body, []byte("skill selection assistant")) && bytes.Contains(r.Body, []byte(tag))
	}
	llm.On(isTools, mockllm.Reply{Text: `{"tools":["bash","NoSuchTool"],"reasoning":"run it"}`})
	llm.On(isSkills, mockllm.Reply{Text: `{"skillIds":["` + strings.ToUpper(name) + `","nope"],"reasoning":"named"}`})
	isTurn := func(r *mockllm.Request) bool {
		return r.Stream && !isTools(r) && !isSkills(r) && strings.Contains(r.LastUserText(), tag)
	}
	llm.On(isTurn, mockllm.Reply{Text: "done " + tag})

	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	n.add(tid, "<thread>")
	ws := wsDial(t, "/ws/threads")
	sentAt := regexp.MustCompile(`\[Message sent-at: [^\]]*\]`)
	norm := func(s string) string { return sentAt.ReplaceAllString(n.str(s), "[Message sent-at: <t>]") }
	var lines []string
	line := func(s string) { lines = append(lines, norm(s)) }
	for i, text := range []string{content, "and again " + content} {
		label := "turn" + itoa(i+1)
		mark := ws.mark()
		ws.send(map[string]any{"type": "generate_response", "data": map[string]any{
			"threadId": tid, "model": model, "enabledMCPServerIds": []string{}, "tools": []string{"__auto__"},
			"userMessage": map[string]any{"role": "user", "parts": []any{map[string]any{"type": "text", "text": text}}},
		}})
		evs := turnEvents(t, ws, mark, tid)
		if indexOf(evs, 0, isType("generation_completed")) < 0 {
			t.Fatalf("%s did not complete; types %v", label, evTypes(evs))
		}
		// Each type's progress in order (the three run in parallel, so
		// their interleaving is not fixed), all before the turn's stream.
		firstDelta := indexOf(evs, 0, isType("message_delta"))
		for _, typ := range []string{"tool_analysis_progress", "memory_retrieval_progress", "skill_analysis_progress"} {
			for j, e := range evs {
				if e["type"] != typ {
					continue
				}
				if firstDelta >= 0 && j > firstDelta {
					t.Fatalf("%s: %s after the stream began", label, typ)
				}
				line(label + " " + typ + " " + string(mustJSON(e["data"])))
			}
		}
	}
	saved := regexp.MustCompile(`\[Memory saved-at: [^\]]*\]`)
	var turns []mockllm.Request
	for _, k := range []mockllm.Kind{mockllm.KindResponses, mockllm.KindChat} {
		reqs := llm.RequestsOf(k)
		var analyses []string
		for i := range reqs {
			r := &reqs[i]
			switch {
			case isTools(r) || isSkills(r):
				kind := "tools"
				if isSkills(r) {
					kind = "skills"
				}
				// The selection prompt's catalog and its macOS-only text are
				// the machine's (bundled skills, platform) and pinned by
				// toolanalysis' own goldens: the digest keeps the lines this
				// test owns and the rest of the request.
				sum := sha256.Sum256([]byte(norm(string(mustJSON(r7bAnalysisBody(r.JSON, n))))))
				analyses = append(analyses, string(k)+" analysis "+kind+" body "+hex.EncodeToString(sum[:8])+" prompt "+string(mustJSON(r.LastUserText())))
			case isTurn(r):
				turns = append(turns, *r)
			}
		}
		// The two analyses of a turn race to the tool model.
		sort.Strings(analyses)
		for _, a := range analyses {
			line(a)
		}
	}
	if len(turns) != 2 {
		t.Fatalf("%d turn requests", len(turns))
	}
	for i, r := range turns {
		label := "turn" + itoa(i+1) + " request "
		line(label + "tools " + strings.Join(r.ToolNames(), ","))
		body := strings.Join(r7bStrings(r.JSON), "\n")
		if a := strings.Index(body, "## Relevant Memories"); a >= 0 {
			sec := body[a:]
			if e := strings.Index(sec, "\"Your Retrievable Context\""); e >= 0 {
				sec = sec[:e]
			}
			line(label + "memory " + string(mustJSON(saved.ReplaceAllString(sec, "[Memory saved-at: <t>]"))))
		} else {
			line(label + "memory none")
		}
		// The always-inject ones in the system prompt, the picks with the
		// message they were picked for.
		secs := r7bOnceRe.FindAllString(body, -1)
		for _, sec := range secs {
			line(label + "skills " + string(mustJSON(sec)))
		}
		if len(secs) == 0 {
			line(label + "skills none")
		}
	}
	// Go mode: Go ran both turns' analyses (none under the kill switches).
	inGo := b24Turns() && os.Getenv("ALMA_NODE_GEN_ANALYSES") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" &&
		os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
	if b24HasLog(t) {
		want := 0
		if inGo {
			want = 2
		}
		if got := strings.Count(b24Log(t), "[turn-analyses] "+tid+" analyzed in Go"); got != want {
			t.Fatalf("Go ran %d of the 2 turns' analyses (want %d)", got, want)
		}
	}
	goldenCompare(t, "r7b-analyses.golden.txt", lines)
}

// r7bAnalysisBody is v with each selection prompt (a string holding
// "selection assistant") cut to its lines that hold one of the test's own
// names (after n's normalization) or the Chrome Relay status.
func r7bAnalysisBody(v any, n *b22Norm) any {
	switch x := v.(type) {
	case string:
		if !strings.Contains(x, "selection assistant") {
			return x
		}
		var keep []string
		for _, l := range strings.Split(n.str(x), "\n") {
			if strings.Contains(l, "<skill>") || strings.Contains(l, "<SKILL>") || strings.Contains(l, "<skillId>") ||
				strings.Contains(l, "<tag>") || strings.Contains(l, "Chrome Relay Status") {
				keep = append(keep, l)
			}
		}
		return strings.Join(keep, "\n")
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = r7bAnalysisBody(e, n)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = r7bAnalysisBody(e, n)
		}
		return out
	}
	return v
}

// r7bOnceRe finds the skills lists (the always-inject ones in the system
// prompt, the picks in a user message) and the references a request carries.
var r7bOnceRe = regexp.MustCompile(`(?s)<available_skills>\n.*?\n</available_skills>|<reference_rules>\n.*?\n</reference_rules>|<referenced_objects>\n.*?\n</referenced_objects>`)

// r7bStrings is every string in v, depth first.
func r7bStrings(v any) []string {
	switch x := v.(type) {
	case string:
		return []string{x}
	case []any:
		var out []string
		for _, e := range x {
			out = append(out, r7bStrings(e)...)
		}
		return out
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var out []string
		for _, k := range keys {
			out = append(out, r7bStrings(x[k])...)
		}
		return out
	}
	return nil
}
