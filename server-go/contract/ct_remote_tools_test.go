//go:build contract

package contract

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/mockllm"
)

// rtFakeSSH comes first on PATH while TestCtRemoteTools runs: a ct-rt-ok
// target runs the remote command locally (the real alma-remote-daemon.mjs
// under the machine's node) and logs which process asked; any other target
// is the real ssh (only `ssh -O exit`, which reaches no host). The host has
// no rg: PATH loses every directory holding one, so Grep takes grep.ts's
// POSIX grep fallback the same way on every machine.
const rtFakeSSH = `#!/bin/sh
tgt=; prev=
for a; do tgt=$prev; prev=$a; done
case "$tgt" in
ct-rt-ok*)
	who=$(basename "$(ps -o comm= -p $PPID)")
	case "$prev" in *--stdio*) echo "$who daemon" >>"$HOME/ct-rt-ssh.log" ;; *) echo "$who exec" >>"$HOME/ct-rt-ssh.log" ;; esac
	p=; IFS=:
	for d in $PATH; do [ -x "$d/rg" ] || p=$p${p:+:}$d; done
	unset IFS
	PATH=$p exec /bin/sh -c "$prev" ;;
esac
exec /usr/bin/ssh "$@"
`

// TestCtRemoteTools: Read, Write, Edit (str_replace and hashline), Grep and
// Glob in a remote (ssh) workspace give the model the same results and leave
// the same files whichever runs them — Node over its remote daemon (node
// mode, go-proxy, ALMA_NODE_REMOTE_TOOLS=1) or the Go turn over the Go
// server's own daemon (go mode, turns/native_remote.go). Calls Go hands back
// (a missing file, a `~` path, no match) run in Node in every mode.
func TestCtRemoteTools(t *testing.T) {
	c := newClient(t)
	sandbox := b33Sandbox(t)
	b33WriteExec(t, filepath.Join(sandbox, "ghbin", "ssh"), rtFakeSSH)
	logPath := filepath.Join(sandbox, "ct-rt-ssh.log")
	os.Remove(logPath)
	t.Cleanup(func() { os.Remove(logPath) })
	if err := os.WriteFile(filepath.Join(sandbox, "ct-rt-home.txt"), []byte("from the host's home\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(filepath.Join(sandbox, "ct-rt-home.txt")) })

	dir := t.TempDir()
	src := "export function sum(a, b) {\n    return a + b;\n}\n\nexport const x = 1;\n"
	files := map[string]string{
		"notes.txt":     "first line\r\nsecond line\r\nthird",
		"edit.txt":      "keep\n  value = 1  \nend\n",
		"src/alpha.txt": "alpha one\nbeta\nAlpha two\n",
		"src/deep/b.go": "package b\n",
		"src/q'uote.md": "it's here\n",
		"r.ts":          src,
		"a.ts":          src,
		"b.ts":          src,
	}
	for name, body := range files {
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	h := c.post("/api/remote-hosts", map[string]any{"sshTarget": uniq("ct-rt-ok"), "name": "RT ok"}).Want(201).Obj()
	hostID := str(h["id"])
	t.Cleanup(func() { c.del("/api/remote-hosts/" + esc(hostID)) })
	wsp := c.post("/api/workspaces", map[string]any{"path": dir, "name": uniq("ct-rt-ws"), "remoteHostId": hostID}).Want(201).Obj()
	t.Cleanup(func() { c.del("/api/workspaces/" + esc(str(wsp["id"]))) })
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	ws := wsDial(t, "/ws/threads")

	n := newB22Norm()
	n.sub(dir, "<root>")
	n.sub(sandbox, "<home>")
	stamp := regexp.MustCompile(`"(updatedAt|modifiedAt)":"[^"]+"`)
	var lines []string
	turn := func(tag string, loadNames []string, calls []mockllm.ToolCall) {
		t.Helper()
		tid := str(ctThread(t, c, map[string]any{"model": model, "workspaceId": str(wsp["id"])})["id"])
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
			return r.Stream && strings.Contains(r.LastUserText(), "ct-remote-tools-"+tag) && !r.HasToolResult(loaded)
		}, mockllm.Reply{ToolCalls: load})
		evs := turnEvents(t, ws, generate(t, ws, tid, model, "ct-remote-tools-"+tag+" go"), tid)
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
			got = rtSortLists(got)
			b, _ := json.Marshal(stamp.ReplaceAllString(n.str(got), `"$1":<t>`))
			lines = append(lines, call.ID+" "+string(b))
		}
	}

	// A turn's tool calls may run at once: the reads see the files as
	// written above, and each write or edit has a file of its own.
	turn("ro", []string{"Read", "Grep", "Glob"}, []mockllm.ToolCall{
		{ID: "call_rt_read", Name: "Read", Args: `{"file_path":"notes.txt","offset":2}`},
		{ID: "call_rt_read_abs", Name: "Read", Args: `{"file_path":` + jsonStr(filepath.Join(dir, "src", "alpha.txt")) + `,"limit":2}`},
		{ID: "call_rt_read_home", Name: "Read", Args: `{"file_path":"~/ct-rt-home.txt"}`},
		{ID: "call_rt_read_missing", Name: "Read", Args: `{"file_path":"missing.txt"}`},
		{ID: "call_rt_read_dir", Name: "Read", Args: `{"file_path":"src"}`},
		{ID: "call_rt_grep", Name: "Grep", Args: `{"pattern":"alpha","path":"src","output_mode":"content","-i":true}`},
		{ID: "call_rt_grep_file", Name: "Grep", Args: `{"pattern":"it's","path":"src/q'uote.md","output_mode":"files_with_matches"}`},
		{ID: "call_rt_grep_files", Name: "Grep", Args: `{"pattern":"beta","path":"."}`},
		{ID: "call_rt_grep_count", Name: "Grep", Args: `{"pattern":"line","output_mode":"count","glob":"*.txt"}`},
		{ID: "call_rt_grep_missing", Name: "Grep", Args: `{"pattern":"x","path":"nope"}`},
		{ID: "call_rt_glob", Name: "Glob", Args: `{"pattern":"src/**","includeStats":false}`},
		{ID: "call_rt_glob_stats", Name: "Glob", Args: `{"pattern":"*.txt"}`},
		{ID: "call_rt_glob_sub", Name: "Glob", Args: `{"pattern":"*.go","path":"src/deep"}`},
	})
	turn("wr", []string{"Write", "Edit"}, []mockllm.ToolCall{
		{ID: "call_rt_write", Name: "Write", Args: `{"file_path":"out/deep/new.txt","content":"héllo\nworld"}`},
		{ID: "call_rt_write_over", Name: "Write", Args: `{"file_path":"src/deep/b.go","content":"package b\n\nconst Y = 2\n"}`},
		// create_directories:false: a missing directory is ENOENT (the tool's
		// contract; Node's streaming placeholder used to make the directory),
		// an existing one is written.
		{ID: "call_rt_write_nodir", Name: "Write", Args: `{"file_path":"nodir/x.txt","content":"no","create_directories":false}`},
		{ID: "call_rt_write_nodir_ok", Name: "Write", Args: `{"file_path":"src/flat.txt","content":"yes","create_directories":false}`},
		{ID: "call_rt_edit", Name: "Edit", Args: `{"file_path":"edit.txt","old_string":"value = 1\nend","new_string":"value = 2\nend"}`},
		{ID: "call_rt_edit_nomatch", Name: "Edit", Args: `{"file_path":"notes.txt","old_string":"zzz","new_string":"y"}`},
		{ID: "call_rt_edit_missing", Name: "Edit", Args: `{"file_path":"nope.txt","old_string":"a","new_string":"b"}`},
	})

	ctPatchSettingsUndo(t, c, map[string]any{"tools": map[string]any{"hashlineEdit": true}})
	t.Cleanup(func() { c.put("/api/settings", map[string]any{"tools": map[string]any{"hashlineEdit": false}}) })
	turn("hl", []string{"Read", "Edit"}, []mockllm.ToolCall{
		{ID: "call_hl_read", Name: "Read", Args: `{"file_path":"r.ts"}`},
		{ID: "call_hl_replace", Name: "Edit", Args: `{"path":"a.ts","edits":[{"op":"replace","pos":"2#ZR","lines":["    return a - b;"]},` +
			`{"op":"prepend","lines":["// head"]},{"op":"replace","pos":"4#SW","end":"5#PT","lines":null}]}`},
		{ID: "call_hl_stale", Name: "Edit", Args: `{"path":"b.ts","edits":[{"op":"replace","pos":"2#ZZ","lines":["x"]}]}`},
	})

	// What the workspace holds afterwards.
	var tree []string
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == dir {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		if d.IsDir() {
			tree = append(tree, "dir "+rel)
			return nil
		}
		b, _ := os.ReadFile(p)
		q, _ := json.Marshal(string(b))
		tree = append(tree, "file "+rel+" "+string(q))
		return nil
	})
	sort.Strings(tree)
	lines = append(lines, tree...)
	goldenCompare(t, "remote_tools.golden", lines)

	// Who ran the daemon: the Go server in go mode (unless a kill switch
	// keeps the tools in Node), never in node mode or with the switch on.
	logb, _ := os.ReadFile(logPath)
	goDaemon := strings.Contains(string(logb), "alma-server daemon")
	killed := os.Getenv("ALMA_NODE_REMOTE_TOOLS") == "1"
	t.Logf("ssh log:\n%s", logb)
	switch mode := os.Getenv("ALMA_CT_SERVER"); {
	case mode == "go" && !killed && !goDaemon:
		t.Errorf("go mode: the Go server never started its remote daemon")
	case (mode == "node" || killed) && goDaemon:
		t.Errorf("%s mode (ALMA_NODE_REMOTE_TOOLS=%q): the Go server started a remote daemon", mode, os.Getenv("ALMA_NODE_REMOTE_TOOLS"))
	}
}

// rtSortLists sorts a result's matches/files/counts: the daemon's walk and
// grep -r follow readdir order, which differs between file systems (both
// servers read the same walk, so the order itself is not what differs).
func rtSortLists(s string) string {
	v, err := jsjson.DecodeString(s)
	m, ok := v.(*jsjson.Object)
	if err != nil || !ok {
		return s
	}
	for _, k := range []string{"matches", "files", "counts"} {
		x, _ := m.Get(k)
		xs, ok := x.([]any)
		if !ok {
			continue
		}
		sort.SliceStable(xs, func(i, j int) bool { return jsjson.MarshalString(xs[i]) < jsjson.MarshalString(xs[j]) })
	}
	return jsjson.MarshalString(m)
}
