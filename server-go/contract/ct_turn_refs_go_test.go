//go:build contract

package contract

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(turnrefs): a turn that @-mentions a message and a snippet, in a
// project that pins a thread, carries the <referenced_objects> block (Go's
// turnrefs in go mode, buildReferencedObjectsContext in node mode).
func TestTurnRefs(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	model := b5Provider(t, c, llm, "openai", nil, nil)
	tag := uniq("ct-trefs")
	dir := ctTempDir(t)
	w := ctWorkspace(t, c, dir)
	wid := str(w["id"])
	llm.On(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), "seed "+tag) },
		mockllm.Reply{Text: "Seed reply " + tag})
	llm.On(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), "use "+tag) },
		mockllm.Reply{Text: "done " + tag})

	ws := wsDial(t, "/ws/threads")
	turn := func(tid, text string) {
		t.Helper()
		mark := ws.mark()
		ws.send(map[string]any{"type": "generate_response", "data": map[string]any{
			"threadId": tid, "model": model, "enabledMCPServerIds": []string{},
			"userMessage": map[string]any{"role": "user", "parts": []any{map[string]any{"type": "text", "text": text}}},
		}})
		if evs := turnEvents(t, ws, mark, tid); indexOf(evs, 0, isType("generation_completed")) < 0 {
			t.Fatalf("turn did not complete; types %v", evTypes(evs))
		}
	}

	src := ctThread(t, c, map[string]any{"model": model, "workspaceId": wid})
	srcID := str(src["id"])
	turn(srcID, "seed "+tag)
	th := c.get("/api/threads/" + esc(srcID)).Want(200).Obj()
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
	sn := c.post("/api/refs/snippets", map[string]any{"threadId": srcID, "text": "Seed reply"}).Want(200).Obj()
	sid := str(sn["id"])
	t.Cleanup(func() { c.del("/api/refs/snippets/" + esc(sid)) })
	c.put("/api/workspaces/"+esc(wid)+"/pinned-references", map[string]any{
		"pins": []any{map[string]any{"uri": "alma://thread/" + srcID, "label": "Src"}},
	}).Want(200)

	tid := str(ctThread(t, c, map[string]any{"model": model, "workspaceId": wid})["id"])
	msgURI := "alma://thread/" + srcID + "/message/" + slot
	text := "use " + tag + " @[M](" + msgURI + ") and @[S](alma://snippet/" + sid + ") @[G](alma://snippet/snip-ct-gone)"
	turn(tid, text)
	var body string
	for _, k := range []mockllm.Kind{mockllm.KindResponses, mockllm.KindChat} {
		for _, r := range llm.RequestsOf(k) {
			if r.Stream && strings.Contains(r.LastUserText(), "use "+tag) {
				body = string(r.Body)
			}
		}
	}
	body = strings.NewReplacer(`\n`, "\n", `\"`, `"`, `<`, "<", `>`, ">", `&`, "&").Replace(body)
	for _, want := range []string{
		"<referenced_objects>\nHow to use references:\n",
		"\nPinned for this project (always in scope",
		"- @Src → alma://thread/" + srcID + " [thread]\n  title: " + title + "\n  " + model + "\n  2 messages (1 from the user), last active ",
		`. Opens with: "seed ` + tag + `" Latest assistant reply: "Seed reply ` + tag + `" Workspace: ` + str(w["path"]) + " (local)\n  → alma thread messages " + srcID +
			"\n  → alma ref resolve alma://thread/" + srcID + " --full  # full transcript\n\nReferenced in the current message:\n",
		"- @M → " + msgURI + " [message]\n  title: Seed reply " + tag + "\n  assistant in \"" + title + "\"\n  Seed reply " + tag +
			"\n  → alma ref resolve " + msgURI + " --full  # full text\n",
		"- @S → alma://snippet/" + sid + " [snippet]\n  title: Seed reply\n  from \"" + title + "\"\n  Seed reply\n",
		"- @G → alma://snippet/snip-ct-gone [snippet] (MISSING)\n  title: snip-ct-gone\n  This object no longer exists (deleted, renamed or moved).\n</referenced_objects>",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	if t.Failed() {
		i := strings.Index(body, "<referenced_objects>")
		if i < 0 {
			i = 0
		}
		t.Fatalf("prompt %.5000s", body[i:])
	}
}
