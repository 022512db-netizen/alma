//go:build contract

package contract

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(turnprompt): the head of the system prompt and the dynamic
// context reach the turn's request (Go's turnprompt.Bridge in go mode,
// assembleBasePrompt over Node's own facts in node mode).
func TestTurnBasePrompt(t *testing.T) {
	c := newClient(t)
	ctSandboxHome(t, c)
	tag := uniq("ct-prompt")
	dir := t.TempDir()
	for _, d := range []string{"outputs", "work", "tmp"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	w := ctWorkspace(t, c, dir)
	ctPatchSettingsUndo(t, c, map[string]any{"chat": map[string]any{"infographicEnabled": true}})

	llm := ctLLM(t)
	model := b5Provider(t, c, llm, "openai", nil, nil)
	llm.On(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), tag) }, mockllm.Reply{Text: "done " + tag})
	tid := str(ctThread(t, c, map[string]any{"model": model, "workspaceId": w["id"]})["id"])

	ws := wsDial(t, "/ws/threads")
	mark := ws.mark()
	before := time.Now()
	ws.send(map[string]any{"type": "generate_response", "data": map[string]any{
		"threadId": tid, "model": model, "enabledMCPServerIds": []string{},
		"userMessage": map[string]any{"role": "user", "parts": []any{map[string]any{"type": "text", "text": "hi " + tag}}},
	}})
	evs := turnEvents(t, ws, mark, tid)
	if indexOf(evs, 0, isType("generation_completed")) < 0 {
		t.Fatalf("turn did not complete; types %v", evTypes(evs))
	}
	var body string
	for _, k := range []mockllm.Kind{mockllm.KindResponses, mockllm.KindChat} {
		reqs := llm.RequestsOf(k)
		for i := range reqs {
			if reqs[i].Stream && strings.Contains(reqs[i].LastUserText(), tag) {
				body = string(reqs[i].Body)
			}
		}
	}
	unq := strings.NewReplacer(`\n`, "\n", `\"`, `"`, `<`, "<", `>`, ">", `&`, "&").Replace(body)
	for _, want := range []string{
		"You are Alma — not an assistant",
		"WORKING DIRECTORY - Your working directory for this conversation is: " + dir + ".",
		"OUTPUTS CONVENTION",
		"SKILLS FIRST",
		"<notification_protocol>",
		"⚠️ SETUP NEEDED",
		"INFOGRAPHIC VISUALIZATION",
		"LIVE CODING MUSIC",
		"READ-ONLY AUTHORITY",
		"<reminder>Authoritative Local DateTime: " + before.Format("2006-01-02"),
		"EMOTION SYSTEM",
	} {
		if !strings.Contains(unq, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
	if t.Failed() {
		t.Logf("request: %.6000s", unq)
	}
}
