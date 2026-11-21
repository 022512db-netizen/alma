//go:build contract

package contract

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// Request build R7b2: a Go turn asks Go for its tool catalog and tool keys
// in one turn_tools frame on the bridge socket, once its skills are known,
// instead of the two /turn/tools calls; the ToolSearch/artifacts guide waits
// for the catalog. Auto tools and auto skills with an MCP server (two turns),
// a chat with its skills turned off (no Skill tool, the keys worked out
// without it), and an artifacts chat: the tools offered, their declarations,
// and where the guide, the artifacts guidance and <available_skills> sit in
// the system prompt are the same in node and go modes
// (contract/testdata/r7b-tools.golden.txt, recorded in node mode).
func TestCtTurnToolsFrame(t *testing.T) {
	c := newClient(t)
	ctSkillsCleanup(t, c)
	llm := ctLLM(t)
	model := b6Provider(t, c, "custom", llm.URL+"/v1", "mock-ct-r7bt", map[string]any{"apiFormat": "openai-chat"})
	mcToolModel(t, c, model)
	srv := b7MCPServer(t, c)
	tag := uniq("ct-r7bt")
	name := uniq("ct-r7btskill")
	personal := ctPersonalSkillsPath(t, c)
	ctWriteSkill(t, personal, name, ctSkillMD(name, "Fetches "+tag, "allowed-tools:\n  - WebFetch\n", "\n# Body\n"))
	c.post("/api/skills/refresh", map[string]any{}).Want(200)

	n := newB22Norm()
	n.add(tag, "<tag>")
	n.add(name, "<skill>")
	n.add(personal, "<personal>")
	n.add(srv, "<srv>")
	n.add(model, "<model>")

	analysis := func(kind, leg, reply string) {
		llm.On(func(r *mockllm.Request) bool {
			return bytes.Contains(r.Body, []byte(kind+" selection assistant")) && bytes.Contains(r.Body, []byte(tag+" "+leg))
		}, mockllm.Reply{Text: reply})
	}
	analysis("tool", "auto1", `{"tools":["Grep","`+srv+`__echo"],"reasoning":"r"}`)
	analysis("skill", "auto1", `{"skillIds":["`+name+`"],"reasoning":"named"}`)
	analysis("tool", "auto2", `{"tools":[],"reasoning":"none"}`)
	analysis("skill", "auto2", `{"skillIds":[],"reasoning":"none"}`)
	analysis("tool", "off", `{"tools":["Glob"],"reasoning":"r"}`)
	analysis("skill", "off", `{"skillIds":[],"reasoning":"none"}`)

	var lines []string
	var tids []string
	turn := func(label, tid, text string, tools, mcp []string) {
		t.Helper()
		lines = append(lines, ttTurn(t, c, llm, label, tid, model, text, tools, mcp, n.str)...)
		var req *mockllm.Request
		for _, r := range llm.RequestsOf(mockllm.KindChat) {
			if r.Stream && r.IsGeneration() && strings.Contains(r.LastUserText(), text) {
				req = &r
				break
			}
		}
		if req == nil {
			t.Fatalf("%s: no generation request", label)
		}
		var body struct {
			Tools    json.RawMessage `json:"tools"`
			Messages []struct {
				Role    string `json:"role"`
				Content any    `json:"content"`
			} `json:"messages"`
		}
		if err := json.Unmarshal(req.Body, &body); err != nil {
			t.Fatalf("%s: request body: %v", label, err)
		}
		sum := sha256.Sum256([]byte(n.str(string(body.Tools))))
		lines = append(lines, "  tools digest "+hex.EncodeToString(sum[:8]))
		system := ""
		for _, m := range body.Messages {
			if m.Role == "system" {
				system += strings.Join(r7bStrings(m.Content), "\n")
			}
		}
		system = n.str(system)
		// Where the guide, the artifacts guidance and the skills list sit.
		type mark struct {
			name, at string
			pos      int
		}
		var marks []mark
		first, last := -1, -1
		for _, m := range []mark{
			{name: "guide", at: "\nTOOL DISCOVERY - "},
			{name: "artifacts", at: "## Artifacts Mode - Workspace-Based Development"},
			{name: "skills", at: "<available_skills>\n"},
			{name: "skills-end", at: "</available_skills>"},
		} {
			i := strings.Index(system, m.at)
			if i < 0 {
				continue
			}
			m.pos = i
			marks = append(marks, m)
			if first < 0 || i < first {
				first = i
			}
			if e := i + len(m.at); e > last {
				last = e
			}
		}
		seg := "none"
		if first >= 0 {
			s := sha256.Sum256([]byte(system[first:last]))
			seg = hex.EncodeToString(s[:8])
			if os.Getenv("R7B_DUMP") != "" {
				t.Logf("%s segment:\n%s", label, system[first:last])
			}
		}
		// Offsets are relative to the first mark (the head before it holds the time).
		rel := make([]string, 0, len(marks))
		for _, m := range marks {
			rel = append(rel, m.name+"+"+itoa(m.pos-first))
		}
		lines = append(lines, "  system "+strings.Join(rel, " ")+" segment "+seg)
	}

	// Auto tools and auto skills, an MCP server; the second turn picks nothing.
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	n.add(tid, "<thread1>")
	tids = append(tids, tid)
	turn("auto1", tid, tag+" auto1", []string{"__auto__"}, []string{srv})
	turn("auto2", tid, tag+" auto2", []string{"__auto__"}, []string{srv})

	// Skills turned off: no Skill tool, and the keys are worked out without it.
	tid = str(ctThread(t, c, map[string]any{"model": model})["id"])
	tids = append(tids, tid)
	n.add(tid, "<thread2>")
	c.put("/api/threads/"+esc(tid), map[string]any{"skillIds": []any{}}).Want(200)
	// No always-inject skill either: the turn has no skills, so no Skill tool.
	for _, v := range c.get("/api/skills").Want(200).Obj()["skills"].([]any) {
		sk, _ := v.(map[string]any)
		if sk["alwaysInject"] == true && sk["enabled"] == true {
			id := str(sk["id"])
			c.put("/api/skills/"+esc(id), map[string]any{"enabled": false}).Want(200)
			t.Cleanup(func() { c.put("/api/skills/"+esc(id), map[string]any{"enabled": true}) })
		}
	}
	turn("skills off", tid, tag+" off", []string{"__auto__"}, []string{srv})
	turn("skills off explicit", tid, tag+" offx", []string{"Read", "Skill", "Bash"}, []string{})

	// Artifacts mode.
	tid = ttImportThread(t, c, model, map[string]any{}, 1, nil, "")
	n.add(tid, "<thread3>")
	tids = append(tids, tid)
	turn("artifacts", tid, tag+" artifacts", []string{"Read", "Write"}, []string{})

	// Go mode: Go answered every turn's tools (none under the kill switches).
	inGo := b24Turns() && os.Getenv("ALMA_NODE_GEN_TOOLS") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" &&
		os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
	if b24HasLog(t) {
		log := b24Log(t)
		for i, tid := range tids {
			want := map[int]int{0: 2, 1: 2, 2: 1}[i]
			if !inGo {
				want = 0
			}
			if got := strings.Count(log, "[turn-tools] "+tid+" tools in Go (catalog true"); got != want {
				t.Fatalf("thread %d: Go answered %d turns' tools (want %d)", i, got, want)
			}
		}
	}
	goldenCompare(t, "r7b-tools.golden.txt", lines)
}
