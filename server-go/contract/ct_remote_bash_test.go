//go:build contract

package contract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// TestCtRemoteBash: Bash (foreground, background, timeout, exit codes,
// quoting, the environment the host sees, a missing root), BashOutput and
// KillShell in a remote (ssh) workspace give the model the same results
// whichever server spawns the ssh — Node's shellManager (node mode,
// go-proxy, ALMA_NODE_REMOTE_BASH=1) or the Go turn (go mode,
// turns/native_remote_bash.go). The ssh is ct_remote_tools_test.go's fake:
// it runs buildRemoteShellArgs's remote command locally and logs which
// process spawned it.
func TestCtRemoteBash(t *testing.T) {
	c := newClient(t)
	sandbox := b33Sandbox(t)
	b33WriteExec(t, filepath.Join(sandbox, "ghbin", "ssh"), rtFakeSSH)
	logPath := filepath.Join(sandbox, "ct-rt-ssh.log")
	os.Remove(logPath)
	t.Cleanup(func() { os.Remove(logPath) })

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "here.txt"), []byte("on the host\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := c.post("/api/remote-hosts", map[string]any{"sshTarget": uniq("ct-rt-ok"), "name": "RB ok"}).Want(201).Obj()
	hostID := str(h["id"])
	t.Cleanup(func() { c.del("/api/remote-hosts/" + esc(hostID)) })
	wsp := c.post("/api/workspaces", map[string]any{"path": dir, "name": uniq("ct-rb-ws"), "remoteHostId": hostID}).Want(201).Obj()
	t.Cleanup(func() { c.del("/api/workspaces/" + esc(str(wsp["id"]))) })
	gone := filepath.Join(dir, "gone")
	wspGone := c.post("/api/workspaces", map[string]any{"path": gone, "name": uniq("ct-rb-gone"), "remoteHostId": hostID}).Want(201).Obj()
	t.Cleanup(func() { c.del("/api/workspaces/" + esc(str(wspGone["id"]))) })
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	ws := wsDial(t, "/ws/threads")

	n := newB22Norm()
	n.sub(dir, "<root>")
	n.sub(sandbox, "<home>")
	norm := []struct {
		re   *regexp.Regexp
		with string
	}{
		{regexp.MustCompile(`"durationMs":\d+`), `"durationMs":<ms>`},
		{regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`), `<uuid>`},
		{regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?Z`), `<ts>`},
		// listBackgroundShells is process-wide, and whether this turn's own
		// background shells are in it yet depends on tool-call scheduling.
		{regexp.MustCompile(`(?s)(Recent shells:\n).*$`), `${1}<shells>`},
		// The host sh's own cd complaint differs between shells (dash, bash).
		{regexp.MustCompile(`"stderr":"(?:[^"\\]|\\.)*?(alma: remote working directory is missing)`), `"stderr":"<sh: cd failed>\n${1}`},
	}
	var lines []string
	turn := func(tag, workspaceID string, loadNames []string, calls []mockllm.ToolCall) map[string]string {
		t.Helper()
		tid := str(ctThread(t, c, map[string]any{"model": model, "workspaceId": workspaceID})["id"])
		last := calls[len(calls)-1].ID
		var load []mockllm.ToolCall
		for _, name := range loadNames {
			load = append(load, mockllm.ToolCall{ID: "call_" + tag + "_load_" + name, Name: name, Args: `{}`})
		}
		loaded := load[len(load)-1].ID
		llm.On(func(r *mockllm.Request) bool { return r.Stream && r.HasToolResult(last) }, mockllm.Reply{Text: tag + " done"})
		llm.Once(func(r *mockllm.Request) bool {
			return r.Stream && r.HasToolResult(loaded) && !r.HasToolResult(last)
		}, mockllm.Reply{ToolCalls: calls})
		llm.Once(func(r *mockllm.Request) bool {
			return r.Stream && strings.Contains(r.LastUserText(), "ct-remote-bash-"+tag) && !r.HasToolResult(loaded)
		}, mockllm.Reply{ToolCalls: load})
		evs := turnEvents(t, ws, generate(t, ws, tid, model, "ct-remote-bash-"+tag+" go"), tid)
		var follow *mockllm.Request
		for _, r := range llm.RequestsOf(mockllm.KindChat) {
			if r.Stream && r.HasToolResult(last) {
				r := r
				follow = &r
			}
		}
		if follow == nil {
			t.Fatalf("%s: no follow-up request with the tool results; types %v", tag, evTypes(evs))
		}
		results := map[string]string{}
		var body any
		if err := json.Unmarshal(follow.Body, &body); err != nil {
			t.Fatal(err)
		}
		var walk func(v any)
		walk = func(v any) {
			switch x := v.(type) {
			case map[string]any:
				if id, ok := x["tool_call_id"].(string); ok {
					switch cv := x["content"].(type) {
					case string:
						results[id] = cv
					default:
						b, _ := json.Marshal(cv)
						results[id] = string(b)
					}
				}
				for _, e := range x {
					walk(e)
				}
			case []any:
				for _, e := range x {
					walk(e)
				}
			}
		}
		walk(body)
		for _, call := range calls {
			got, ok := results[call.ID]
			if !ok {
				t.Errorf("%s: no tool result in the follow-up request", call.ID)
				continue
			}
			got = n.str(got)
			for _, r := range norm {
				got = r.re.ReplaceAllString(got, r.with)
			}
			b, _ := json.Marshal(got)
			lines = append(lines, call.ID+" "+string(b))
		}
		return results
	}
	bashID := func(result string) string {
		var v struct {
			ID string `json:"bash_id"`
		}
		if err := json.Unmarshal([]byte(result), &v); err != nil || v.ID == "" {
			t.Fatalf("no bash_id in %s", result)
		}
		return v.ID
	}

	wsID := str(wsp["id"])
	first := turn("fg", wsID, []string{"Bash", "BashOutput", "KillShell"}, []mockllm.ToolCall{
		{ID: "call_rb_basic", Name: "Bash", Args: `{"command":"pwd; cat here.txt; echo err >&2","description":"basic"}`},
		{ID: "call_rb_exit", Name: "Bash", Args: `{"command":"echo before; exit 3","description":"exit","timeout":20000}`},
		{ID: "call_rb_env", Name: "Bash", Args: `{"command":"echo \"$CI $DEBIAN_FRONTEND $GIT_TERMINAL_PROMPT ${ALMA_THREAD_ID:-no-thread} ` +
			`${ALMA_TOOL_CALL_ID:-no-call} ${RTK_DB_PATH:-no-rtk}\"","description":"env"}`},
		{ID: "call_rb_quote", Name: "Bash", Args: `{"command":"printf '%s|%s|%s\\n' \"it's\" 'a\"b' \"$(printf 'x\\\\y')\"","description":"quote"}`},
		{ID: "call_rb_timeout", Name: "Bash", Args: `{"command":"echo start; sleep 6; echo late","description":"slow","timeout":1500}`},
		{ID: "call_rb_bg", Name: "Bash", Args: `{"command":"echo bg-start; sleep 1; echo bg-err >&2; echo bg-end","description":"bg","run_in_background":true}`},
		{ID: "call_rb_bg_kill", Name: "Bash", Args: `{"command":"echo k-start; sleep 30; echo k-never","description":"kill me","run_in_background":true}`},
		{ID: "call_rb_out_missing", Name: "BashOutput", Args: `{"bash_id":"no-such-shell","block":false}`},
		{ID: "call_rb_kill_missing", Name: "KillShell", Args: `{"shell_id":"no-such-shell"}`},
	})
	bg, kill := bashID(first["call_rb_bg"]), bashID(first["call_rb_bg_kill"])
	turn("out", wsID, []string{"BashOutput", "KillShell"}, []mockllm.ToolCall{
		{ID: "call_rb_out", Name: "BashOutput", Args: `{"bash_id":"` + bg + `"}`},
		{ID: "call_rb_kill", Name: "KillShell", Args: `{"shell_id":"` + kill + `"}`},
	})
	turn("after", wsID, []string{"BashOutput"}, []mockllm.ToolCall{
		{ID: "call_rb_out_killed", Name: "BashOutput", Args: `{"bash_id":"` + kill + `"}`},
		{ID: "call_rb_out_filter", Name: "BashOutput", Args: `{"bash_id":"` + bg + `","filter":"end","block":false}`},
	})
	turn("gone", str(wspGone["id"]), []string{"Bash"}, []mockllm.ToolCall{
		{ID: "call_rb_gone", Name: "Bash", Args: `{"command":"echo never","description":"gone root"}`},
	})
	goldenCompare(t, "remote_bash.golden", lines)

	// Who spawned the ssh: the Go server in go mode (unless a kill switch
	// keeps Bash in Node), never in node mode or with a switch on.
	logb, _ := os.ReadFile(logPath)
	goExec := strings.Count(string(logb), "alma-server exec")
	killed := os.Getenv("ALMA_NODE_REMOTE_BASH") == "1" || os.Getenv("ALMA_NODE_REMOTE_TOOLS") == "1" || os.Getenv("ALMA_GO_NATIVE_BASH") == "0"
	t.Logf("ssh log:\n%s", logb)
	switch mode := os.Getenv("ALMA_CT_SERVER"); {
	case mode == "go" && !killed && goExec < 8:
		t.Errorf("go mode: the Go server spawned %d remote shells, want 8", goExec)
	case (mode != "go" || killed) && goExec > 0:
		t.Errorf("%s mode (kill switch %v): the Go server spawned %d remote shells", mode, killed, goExec)
	}
}
