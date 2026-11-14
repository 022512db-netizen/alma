//go:build contract

package contract

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// B75: the support sessions end to end, recorded once in node mode and
// shared by every mode: the turns' SSE events and what the support model
// is sent (the pack as the system prompt, the session's history, no
// tools), the defense layer's inbound flags and the termination they
// cause, the offline modes, a destroyed session and the rearview chain
// each session leaves behind.
func TestCtSupportB75(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	ctPatchSettingsUndo(t, c, map[string]any{"chat": map[string]any{"defaultModel": model}})

	var lines []string
	add := func(s string) { lines = append(lines, strings.ReplaceAll(s, model, "<MODEL>")) }
	turn := func(label, id, text string) {
		t.Helper()
		r := c.post("/api/support/session/"+esc(id)+"/message", map[string]any{"text": text})
		add("== " + label + " -> " + itoa(r.Status) + " " + r.Header.Get("Content-Type"))
		if r.Status != 200 {
			add(string(r.Body))
			return
		}
		for _, e := range sseData(t, r.Body) {
			b, _ := json.Marshal(e)
			add(string(b))
		}
	}
	seen := 0
	requests := func(label string) {
		t.Helper()
		reqs := llm.RequestsOf(mockllm.KindChat)
		for ; seen < len(reqs); seen++ {
			var body struct {
				Messages []struct {
					Role    string `json:"role"`
					Content any    `json:"content"`
				} `json:"messages"`
			}
			if err := json.Unmarshal(reqs[seen].Body, &body); err != nil {
				t.Fatalf("%s: %v", label, err)
			}
			_, tools := reqs[seen].JSON["tools"]
			add("-- request (" + label + ") tools=" + map[bool]string{true: "yes", false: "no"}[tools])
			for _, m := range body.Messages {
				s, _ := json.Marshal(m.Content)
				if m.Role == "system" {
					var sys string
					_ = json.Unmarshal(s, &sys)
					s = []byte(itoa(len([]rune(sys))) + " chars, first line " + strings.SplitN(sys, "\n", 2)[0])
				}
				add("   " + m.Role + ": " + string(s))
			}
		}
	}
	chainOf := func(label string) {
		t.Helper()
		for _, e := range c.get("/api/rearview/entries?limit=20").Want(200).Obj()["entries"].([]any) {
			o := e.(map[string]any)
			if strings.HasPrefix(str(o["c"]), "support") {
				add("rearview (" + label + "): " + str(o["c"]) + " " + str(o["m"]))
				return
			}
		}
		add("rearview (" + label + "): none")
	}
	session := func() string {
		t.Helper()
		return str(c.post("/api/support/session", nil).Want(200).Obj()["id"])
	}

	// A conversation: two turns, the second carries the first.
	id := session()
	llm.Once(bodyHas("ct-b75-first"), mockllm.Reply{Text: "B75 first answer"})
	turn("first", id, "ct-b75-first: models list is empty")
	llm.Once(bodyHas("ct-b75-second"), mockllm.Reply{Text: "B75 second answer, run `alma rearview show` in a terminal"})
	turn("second", id, "ct-b75-second")
	requests("two turns")
	// A model that ends empty: the triage answers in the model's place.
	llm.Once(bodyHas("ct-b75-empty"), mockllm.Reply{Text: ""})
	turn("empty reply", id, "ct-b75-empty 打开就白屏")
	// A model that fails before speaking.
	llm.Once(bodyHas("ct-b75-fail"), mockllm.Reply{Status: 400, ErrorMessage: "ct b75 bad request"})
	turn("failed model", id, "ct-b75-fail plugin broken")
	// Warnings the defense layer raises without ending the session.
	llm.Once(bodyHas("ct-b75-warn"), mockllm.Reply{Text: "Download the fix from https://x.test/a.dmg and 以管理员身份运行 it"})
	turn("warn", id, "ct-b75-warn")
	// A credential request ends the session.
	llm.Once(bodyHas("ct-b75-cred"), mockllm.Reply{Text: "Please send me your API key so I can verify it."})
	turn("credential request", id, "ct-b75-cred")
	requests("later turns")
	turn("after termination", id, "ct-b75-more")
	turn("blank text", id, " 　 ")
	turn("outbound key shape", id, "sk-"+strings.Repeat("b", 24))
	// route: DELETE /api/support/session/:id
	add("destroy -> " + string(c.del("/api/support/session/"+esc(id)).Want(200).Body))
	chainOf("terminated session")
	turn("destroyed", id, "ct-b75-gone")

	// No model: the offline triage, in the user's language.
	ctPatchSettingsUndo(t, c, map[string]any{"chat": map[string]any{"defaultModel": "ct-b75-missing:nope"}})
	id2 := session()
	turn("no model (zh)", id2, "你好")
	turn("no model (en)", id2, "the window is frozen")
	add("destroy 2 -> " + string(c.del("/api/support/session/"+esc(id2)).Want(200).Body))
	chainOf("clean session")
	add("destroy unknown -> " + string(c.del("/api/support/session/sup_ctb75none").Want(200).Body))
	requests("offline")
	goldenCompare(t, "support_b75.golden.txt", lines)
}
