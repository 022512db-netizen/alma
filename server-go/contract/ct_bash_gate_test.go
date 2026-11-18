//go:build contract

package contract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// A command quickLocalAnalysis cannot decide (neither safe nor dangerous),
// so the analyzer asks the tool model; it runs harmlessly.
const bgCmd = "test -d / && echo ct-gate-ran"

// bgPrompt is getBashAnalysisPrompt('en') from bash-analyzer.ts.
func bgPrompt(t *testing.T) string {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("..", "..", "electron", "tools", "bash-analyzer.ts"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(src)
	i := strings.Index(s, "return `You are a security analyzer")
	if i < 0 {
		t.Fatal("bash-analyzer.ts: template not found")
	}
	i += len("return `")
	j := strings.Index(s[i:], "`;")
	return strings.ReplaceAll(s[i:i+j], "${languageName}", "English")
}

// bgAnalysis answers the analyzer's call for cmd with reply and returns a
// check of the request the tool model got.
func (r *apRig) bgAnalysis(cmd, reply string) func() {
	match := func(q *mockllm.Request) bool {
		return !q.Stream && q.LastUserText() == "Analyze this bash command: "+cmd
	}
	r.llm.Once(match, mockllm.Reply{Text: reply})
	return func() {
		r.t.Helper()
		var got []mockllm.Request
		for _, q := range r.llm.RequestsOf(mockllm.KindChat) {
			if match(&q) {
				got = append(got, q)
			}
		}
		if len(got) != 1 {
			r.t.Fatalf("analyzer calls: %d", len(got))
		}
		msgs, _ := got[0].JSON["messages"].([]any)
		b, _ := json.Marshal(msgs)
		want, _ := json.Marshal([]any{
			map[string]any{"role": "system", "content": bgPrompt(r.t)},
			map[string]any{"role": "user", "content": "Analyze this bash command: " + cmd},
		})
		if string(b) != string(want) {
			r.t.Fatalf("analyzer messages:\n got %s\nwant %s", b, want)
		}
		if got[0].Model != strings.SplitN(r.model, ":", 2)[1] {
			r.t.Fatalf("analyzer model %q", got[0].Model)
		}
	}
}

// TestCtBashGateAnalyzerAsks: the tool model's verdict (high risk, its own
// description) shapes the card; a denial with a reason reaches the model and
// the persisted part.
func TestCtBashGateAnalyzerAsks(t *testing.T) {
	r := newAPRig(t)
	mcToolModel(t, r.c, r.model)
	check := r.bgAnalysis(bgCmd, "Here you go:\n```json\n{\"needsPermission\": true, \"description\": \"Checks a directory\", \"riskLevel\": \"high\"}\n```")
	amark := r.ap.mark()
	tid, mark := r.turn("ct-bg-asks", apBash("call_bg_ask", bgCmd))
	m := r.ap.waitFor(amark, 30*time.Second, "show call_bg_ask", func(m map[string]any) bool {
		return isType("show")(m) && dig(m, "request", "metadata", "toolCallId") == "call_bg_ask"
	})
	id := str(dig(m, "request", "requestId"))
	want := apNorm(map[string]any{"type": "show", "request": map[string]any{
		"requestId": "<id>", "source": "bash", "title": "Allow Bash Command?",
		"message":      "Checks a directory\nCommand:\n" + bgCmd + "\nRisk level: HIGH\nThis command may modify files.",
		"confirmLabel": "Allow", "cancelLabel": "Deny", "type": "danger", "threadId": tid,
		"metadata": map[string]any{"toolCallId": "call_bg_ask", "riskLevel": "high", "command": bgCmd, "isSubagent": false},
	}}, "")
	if got := apNorm(m, id); got != want {
		t.Fatalf("show:\n got %s\nwant %s", got, want)
	}
	check()
	r.answer(id, map[string]any{"action": "deny_with_reason", "reason": "no"})
	r.completed(mark, tid)
	if got := r.results("call_bg_ask")["call_bg_ask"]; !strings.Contains(got, "[Bash Permission] Command denied by user: no") || strings.Contains(got, "ct-gate-ran") {
		t.Fatalf("tool result %q", got)
	}
	if got, want := r.part(tid, "call_bg_ask"), `{"approvalDecision":{"action":"deny_with_reason","decidedAt":"<t>","reason":"no"},"errorText":"[Bash Permission] Command denied by user: no","state":"output-error"}`; got != want {
		t.Fatalf("part:\n got %s\nwant %s", got, want)
	}
}

// TestCtBashGateAnalyzerAllows: a "no permission needed" verdict runs the
// command with no card; an unparseable one falls back to asking (medium).
func TestCtBashGateAnalyzerAllows(t *testing.T) {
	r := newAPRig(t)
	mcToolModel(t, r.c, r.model)
	const cmd2 = "test -d / && echo ct-gate-two"
	check := r.bgAnalysis(bgCmd, `{"needsPermission": false, "riskLevel": "safe"}`)
	check2 := r.bgAnalysis(cmd2, "I cannot tell.")
	amark := r.ap.mark()
	tid, mark := r.turn("ct-bg-allows", apBash("call_bg_ok", bgCmd), apBash("call_bg_def", cmd2))
	m := r.ap.waitFor(amark, 30*time.Second, "show call_bg_def", func(m map[string]any) bool {
		return isType("show")(m)
	})
	if dig(m, "request", "metadata", "toolCallId") != "call_bg_def" {
		t.Fatalf("card for %v", dig(m, "request", "metadata", "toolCallId"))
	}
	if got := str(dig(m, "request", "message")); got != "Execute command: "+cmd2+"\nCommand:\n"+cmd2+"\nRisk level: MEDIUM" {
		t.Fatalf("default message %q", got)
	}
	check()
	check2()
	r.answer(str(dig(m, "request", "requestId")), map[string]any{"action": "allow_once"})
	r.completed(mark, tid)
	res := r.results("call_bg_def")
	if !strings.Contains(res["call_bg_ok"], "ct-gate-ran") || !strings.Contains(res["call_bg_def"], "ct-gate-two") {
		t.Fatalf("results %v", res)
	}
	if got, want := r.part(tid, "call_bg_ok"), `{"approvalDecision":null,"errorText":null,"state":"output-available"}`; got != want {
		t.Fatalf("allowed part:\n got %s\nwant %s", got, want)
	}
}
