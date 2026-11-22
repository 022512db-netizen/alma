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

// TestCtRunScriptSessionG3c: the run_script session's own surface (G3c
// step 4: in go mode the Go server holds it, internal/ptchost). One run
// calls the sandbox API the ways a script can: a Read that works, one that
// fails, a tool that does not exist, a denylisted one, a bad token, and
// listTools() with the session and with a bad token. A second run makes no
// call. The golden is what the model sees, the ptc_inner_call events and
// what the two runs added to /api/ptc/stats (recorded in node mode).
//
// Whether Node still opens and closes the session is the bridge trace's
// (`turn/ptc`: none in go mode; ALMA_NODE_GEN_TASK_RUNTIME, _OWNER and
// _REGISTRY keep it in Node), counted by the script that runs the modes.
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestCtRunScriptSessionG3c sh scripts/contract.sh node
//	CT_RUN=TestCtRunScriptSessionG3c sh scripts/contract.sh go
func TestCtRunScriptSessionG3c(t *testing.T) {
	c := newClient(t)
	sandbox := b33Sandbox(t)
	b33WriteExec(t, filepath.Join(sandbox, "bun", "bun"), `#!/bin/sh
sed -n '/^#CT-SH$/,$p' "$2" >"$2.sh"
exec /bin/sh "$2.sh"
`)
	readFile := filepath.Join(sandbox, "ct-ptc-session.txt")
	if err := os.WriteFile(readFile, []byte("one\ntwo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(readFile) })
	missing := filepath.Join(sandbox, "ct-ptc-session-missing.txt")

	statsBefore := c.get("/api/ptc/stats").Want(200).Obj()

	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	ws := wsDial(t, "/ws/threads")

	code := `#CT-SH
api="$ALMA_API_URL/api/tools"
inv() { printf '%s: ' "$1"; curl -s -w ' %{http_code}' -X POST -H 'Content-Type: application/json' -d "$2" "$api/invoke" | head -c 400; echo; }
sess='"session":"'"$ALMA_PTC_SESSION"'","token":"'"$ALMA_PTC_TOKEN"'"'
inv read '{"name":"Read","args":{"file_path":"` + readFile + `"},'"$sess"'}'
inv missing '{"name":"Read","args":{"file_path":"` + missing + `"},'"$sess"'}'
inv unknown '{"name":"CtNoSuchTool","args":{},'"$sess"'}'
inv denied '{"name":"Task","args":{"description":"x","prompt":"y"},'"$sess"'}'
inv badtoken '{"name":"Read","args":{"file_path":"` + readFile + `"},"session":"'"$ALMA_PTC_SESSION"'","token":"bad"}'
list=$(curl -s "$api/list?session=$ALMA_PTC_SESSION&token=$ALMA_PTC_TOKEN")
for n in Read Bash Task run_script; do
  case "$list" in *'"name":"'$n'"'*) echo "list $n yes" ;; *) echo "list $n no" ;; esac
done
echo "list badtoken $(curl -s -o /dev/null -w '%{http_code}' "$api/list?session=$ALMA_PTC_SESSION&token=bad")"
`
	args := func(code string) string {
		b, _ := json.Marshal(code)
		return `{"description":"ct","code":` + string(b) + `}`
	}
	calls := []mockllm.ToolCall{
		{ID: "call_ptcs_calls", Name: "run_script", Args: args(code)},
		{ID: "call_ptcs_none", Name: "run_script", Args: args("#CT-SH\necho quiet\n")},
	}
	const tag = "ct-run-script-session-g3c"
	mine := func(r *mockllm.Request) bool { return r.Stream && strings.Contains(string(r.Body), tag) }
	prev := ""
	for _, call := range calls {
		after, cur := prev, call
		llm.Once(func(r *mockllm.Request) bool {
			return mine(r) && (after == "" || r.HasToolResult(after)) && !r.HasToolResult(cur.ID)
		}, mockllm.Reply{ToolCalls: []mockllm.ToolCall{cur}})
		prev = call.ID
	}
	last := prev
	llm.On(func(r *mockllm.Request) bool { return mine(r) && r.HasToolResult(last) }, mockllm.Reply{Text: tag + " done"})
	evs := turnEvents(t, ws, generate(t, ws, tid, model, tag+" go"), tid)

	duration := regexp.MustCompile(`(\\*"durationMs\\*":)\d+`)
	innerID := regexp.MustCompile(`ptc-(\w+)-\d+-[0-9a-z]+`)
	started := regexp.MustCompile(`("startedAt":)"[^"]*"`)
	norm := func(s string) string {
		s = strings.ReplaceAll(s, readFile, "<file>")
		s = strings.ReplaceAll(s, missing, "<missing>")
		s = strings.ReplaceAll(s, sandbox, "<sandbox>")
		s = duration.ReplaceAllString(s, "${1}<N>")
		s = innerID.ReplaceAllString(s, "ptc-$1-<id>")
		return started.ReplaceAllString(s, `${1}"<t>"`)
	}
	var lines []string
	results := map[string]string{}
	for _, r := range llm.RequestsOf(mockllm.KindChat) {
		if !r.Stream {
			continue
		}
		var body struct {
			Messages []map[string]any `json:"messages"`
		}
		if err := json.Unmarshal(r.Body, &body); err != nil {
			t.Fatal(err)
		}
		for _, m := range body.Messages {
			if id, _ := m["tool_call_id"].(string); strings.HasPrefix(id, "call_ptcs_") {
				results[id] = str(m["content"])
			}
		}
	}
	for _, call := range calls {
		if results[call.ID] == "" {
			t.Errorf("%s: no result", call.ID)
		}
		lines = append(lines, call.ID+" model: "+norm(results[call.ID]))
	}
	for _, m := range evs {
		if m["type"] != "ptc_inner_call" {
			continue
		}
		b, _ := json.Marshal(map[string]any{"parent": dig(m, "data", "parentToolCallId"), "call": dig(m, "data", "call")})
		lines = append(lines, "event: "+norm(string(b)))
	}
	statsAfter := c.get("/api/ptc/stats").Want(200).Obj()
	for _, k := range []string{"totalRuns", "totalToolCalls", "totalResultTokens", "totalStdoutTokens", "totalSavedTokens"} {
		a, _ := statsAfter[k].(float64)
		b, _ := statsBefore[k].(float64)
		lines = append(lines, "stats "+k+" +"+itoa(int(a-b)))
	}
	goldenCompare(t, "run-script-session-g3c.golden.txt", lines)
}
