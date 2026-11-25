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

// TestCtSessionRemote: every model call of a turn in a remote (ssh)
// workspace names its chat as x-session-id, as a local one does (Discord:
// tangcuyu, chats in a project on an SSH host showed up in Magpie as
// anonymous magpie-xxx sessions).
func TestCtSessionRemote(t *testing.T) {
	// route: POST /api/remote-hosts
	// route: POST /api/workspaces
	// route: POST /api/threads
	// route: GET /api/threads/:id
	// route: WS /ws/threads
	c := newClient(t)
	sandbox := b33Sandbox(t)
	target := uniq("ct-rt-ok-sess")
	if cfg := os.Getenv("CT_REAL_SSH"); cfg != "" {
		// A real sshd (CT_REAL_SSH = an ssh_config whose Host ct-real answers).
		b33WriteExec(t, filepath.Join(sandbox, "ghbin", "ssh"), "#!/bin/sh\nexec /usr/bin/ssh -F "+cfg+" \"$@\"\n")
		target = "ct-real"
	} else {
		b33WriteExec(t, filepath.Join(sandbox, "ghbin", "ssh"), rtFakeSSH)
	}
	llm := ctLLM(t)
	model := b5Provider(t, c, llm, "openai", nil, nil)
	mcToolModel(t, c, model)
	ws := wsDial(t, "/ws/threads")

	h := c.post("/api/remote-hosts", map[string]any{"sshTarget": target, "name": "RT sess"}).Want(201).Obj()
	hostID := str(h["id"])
	t.Cleanup(func() { c.del("/api/remote-hosts/" + esc(hostID)) })

	run := func(name string, remote bool) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("project\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		body := map[string]any{"path": dir, "name": uniq("ct-sess-ws")}
		if remote {
			body["remoteHostId"] = hostID
		}
		wsp := c.post("/api/workspaces", body).Want(201).Obj()
		t.Cleanup(func() { c.del("/api/workspaces/" + esc(str(wsp["id"]))) })

		tag := uniq("ct-sess-" + name)
		call := "call_" + strings.ReplaceAll(tag, "-", "_")
		llm.On(isTitleReq(tag), mockllm.Reply{Text: "Session " + tag})
		llm.On(func(r *mockllm.Request) bool { return r.Stream && r.HasToolResult(call) }, mockllm.Reply{Text: "listed " + tag})
		llm.Once(func(r *mockllm.Request) bool {
			return r.Stream && strings.Contains(r.LastUserText(), tag) && !r.HasToolResult(call) && !isTitleReq(tag)(r)
		}, mockllm.Reply{ToolCalls: []mockllm.ToolCall{{ID: call, Name: "Bash", Args: `{"command":"ls"}`}}})
		tid := str(ctThread(t, c, map[string]any{"model": model, "title": "New Chat", "workspaceId": str(wsp["id"])})["id"])
		from := len(llm.Requests())
		turnEvents(t, ws, generate(t, ws, tid, model, "list the files "+tag), tid)
		want := "Session " + tag
		deadline := time.Now().Add(30 * time.Second)
		got := ""
		for time.Now().Before(deadline) {
			if got = str(c.get("/api/threads/" + esc(tid)).Want(200).Obj()["title"]); got == want {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if got != want {
			t.Fatalf("%s: stored title %q want %q", name, got, want)
		}
		time.Sleep(time.Second) // after-turn side calls
		var bad []string
		reqs := llm.Requests()[from:]
		for _, r := range reqs {
			if r.Kind == mockllm.KindModels || r.Kind == mockllm.KindEmbeddings {
				continue // a model list or an embedding is no conversation of its own
			}
			if s := r.Header.Get("X-Session-Id"); s != tid {
				b := []rune(string(r.Body))
				if len(b) > 200 {
					b = append(b[:200], '…')
				}
				bad = append(bad, string(r.Kind)+" "+r.Path+" x-session-id="+s+" body="+string(b))
			}
		}
		if len(bad) > 0 {
			t.Errorf("%s: %d of %d model calls do not name the chat %s:\n%s", name, len(bad), len(reqs), tid, strings.Join(bad, "\n"))
			return
		}
		t.Logf("%s: %d model calls, all named %s", name, len(reqs), tid)
	}
	run("local", false)
	run("remote", true)
}
