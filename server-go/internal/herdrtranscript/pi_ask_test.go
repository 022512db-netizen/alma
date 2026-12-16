package herdrtranscript

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestPiAskHtmlFormAndBooldeck(t *testing.T) {
	formHTML := `<form>
  <p>Sessions live in memory and are lost on restart.</p>
  <fieldset>
    <legend>Session store</legend>
    <label><input type="radio" name="store" value="sqlite" checked> SQLite: one file, no new service</label>
    <label><input type="radio" name="store" value="redis"> Redis: shared across instances</label>
  </fieldset>
  <fieldset>
    <legend>Modules to include?</legend>
    <label><input type="checkbox" name="mods" value="a" checked> Module A</label>
    <label><input type="checkbox" name="mods" value="b"> Module B</label>
  </fieldset>
  <label>Session lifetime (days) <input type="number" name="ttl_days" value="30" min="1"></label>
</form>`

	name, in := PiTool("ask", obj("html", formHTML))
	if name != "ask_user_question" {
		t.Fatalf("got name %q, want ask_user_question", name)
	}
	qs, _ := get(in, "questions").([]any)
	if len(qs) != 3 {
		t.Fatalf("got %d questions, want 3: %s", len(qs), jsonx.MarshalString(in))
	}
	if get(qs[0], "question") != "Session store" || get(qs[0], "multiSelect") != false {
		t.Fatalf("q0=%s", jsonx.MarshalString(qs[0]))
	}
	opts0, _ := get(qs[0], "options").([]any)
	if len(opts0) != 2 || get(opts0[0], "label") != "SQLite: one file, no new service" || get(opts0[1], "label") != "Redis: shared across instances" {
		t.Fatalf("q0 opts=%s", jsonx.MarshalString(opts0))
	}
	if get(qs[1], "question") != "Modules to include?" || get(qs[1], "multiSelect") != true {
		t.Fatalf("q1=%s", jsonx.MarshalString(qs[1]))
	}
	if get(qs[2], "question") != "Session lifetime (days)" {
		t.Fatalf("q2=%s", jsonx.MarshalString(qs[2]))
	}

	deckHTML := `<form>
  <p>Which findings should I fix?</p>
  <booldeck yes="Fix" no="Ignore">
    <card name="n_plus_one">
      <pre class="mermaid">flowchart LR
  orders --&gt; q1</pre>
      <p>N+1 queries in /orders</p>
    </card>
    <card name="stale_badge"><img src="shots/badge.png" alt="Badge after logout"></card>
  </booldeck>
</form>`
	name, in = PiTool("ask", obj("html", deckHTML))
	if name != "ask_user_question" {
		t.Fatalf("booldeck name=%q", name)
	}
	qs, _ = get(in, "questions").([]any)
	if len(qs) != 2 {
		t.Fatalf("booldeck qs=%s", jsonx.MarshalString(in))
	}
	if get(qs[0], "question") != "N+1 queries in /orders" || get(qs[1], "question") != "Badge after logout" {
		t.Fatalf("booldeck qs=%s", jsonx.MarshalString(in))
	}
	optsDeck, _ := get(qs[0], "options").([]any)
	if len(optsDeck) != 2 || get(optsDeck[0], "label") != "Fix" || get(optsDeck[1], "label") != "Ignore" {
		t.Fatalf("booldeck opts=%s", jsonx.MarshalString(optsDeck))
	}
}

func TestPiAskLegacyQuestionsAndTranscript(t *testing.T) {
	// Legacy structured questions array with `multi` and `description`.
	legacyArgs := obj("questions", []any{
		obj("id", "q1", "question", "Pick one?", "header", "Choice", "options", []any{
			obj("label", "Alpha", "description", "Fast"),
			"Beta",
		}, "multi", true),
	})
	name, in := PiTool("ask", legacyArgs)
	if name != "ask_user_question" {
		t.Fatalf("legacy name=%q", name)
	}
	qs, _ := get(in, "questions").([]any)
	if len(qs) != 1 || get(qs[0], "question") != "Pick one?" || get(qs[0], "header") != "Choice" || get(qs[0], "multiSelect") != true {
		t.Fatalf("legacy=%s", jsonx.MarshalString(in))
	}

	// End-to-end pi transcript: answered via details.answers, answered via JSON text only, timed out, cancelled.
	dir := t.TempDir()
	file := filepath.Join(dir, "s.jsonl")
	lines := []string{
		`{"type":"message","id":"a1","timestamp":"2026-12-16T10:00:00Z","message":{"role":"assistant","timestamp":1765879200000,"stopReason":"toolUse","content":[{"type":"toolCall","id":"c1","name":"ask","arguments":{"html":"<form><fieldset><legend>发版基线</legend><label><input type=\"radio\" name=\"s\" value=\"main\" checked> 基于 main</label><label><input type=\"radio\" name=\"s\" value=\"local\"> 仅本地</label></fieldset></form>"}}]}}`,
		`{"type":"message","id":"r1","timestamp":"2026-12-16T10:00:05Z","message":{"role":"toolResult","toolCallId":"c1","toolName":"ask","isError":false,"content":[{"type":"text","text":"User answers:\n{\n  \"s\": \"main\"\n}"}],"details":{"answers":[{"name":"s","question":"发版基线","answer":"基于 main"}]}}}`,
		`{"type":"message","id":"a2","timestamp":"2026-12-16T10:00:10Z","message":{"role":"assistant","timestamp":1765879210000,"stopReason":"toolUse","content":[{"type":"toolCall","id":"c2","name":"ask","arguments":{"html":"<form><booldeck yes=\"Fix\" no=\"Skip\"><card name=\"bug\"><p>Fix N+1?</p></card></booldeck></form>"}}]}}`,
		`{"type":"message","id":"r2","timestamp":"2026-12-16T10:00:15Z","message":{"role":"toolResult","toolCallId":"c2","toolName":"ask","isError":false,"content":[{"type":"text","text":"User answers:\n{\"bug\": true}\n\nOption notes:\n- Fix N+1?: Fix [bug=true] — asap"}]}}`,
		`{"type":"message","id":"a3","timestamp":"2026-12-16T10:00:20Z","message":{"role":"assistant","timestamp":1765879220000,"stopReason":"toolUse","content":[{"type":"toolCall","id":"c3","name":"ask","arguments":{"html":"<form><label>Note <input name=\"n\"></label></form>"}}]}}`,
		`{"type":"message","id":"r3","timestamp":"2026-12-16T10:00:25Z","message":{"role":"toolResult","toolCallId":"c3","toolName":"ask","isError":false,"content":[{"type":"text","text":"The ask timed out before the user answered its required fields; no answer was given."}],"details":{"answers":[],"timedOut":true}}}`,
		`{"type":"message","id":"a4","timestamp":"2026-12-16T10:00:30Z","message":{"role":"assistant","timestamp":1765879230000,"stopReason":"toolUse","content":[{"type":"toolCall","id":"c4","name":"ask","arguments":{"html":"<form><label>Confirm <input name=\"ok\"></label></form>"}}]}}`,
		`{"type":"message","id":"r4","timestamp":"2026-12-16T10:00:35Z","message":{"role":"toolResult","toolCallId":"c4","toolName":"ask","isError":true,"content":[{"type":"text","text":"Ask input was cancelled"}],"details":{}}}`,
	}
	if err := os.WriteFile(file, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tr := &Transcript{Path: file, Format: Pi}
	page, err := tr.ReadBefore(-1, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 4 {
		t.Fatalf("got %d items, want 4", len(page.Items))
	}
	wantR0 := `Your questions have been answered: "发版基线"="基于 main". You can now continue with these answers in mind.`
	if page.Items[0].Tool.name() != "ask_user_question" || page.Items[0].Tool.vals["result"] != wantR0 {
		t.Fatalf("item0 name=%q result=%q", page.Items[0].Tool.name(), page.Items[0].Tool.vals["result"])
	}
	wantR1 := `Your questions have been answered: "Fix N+1?"="Fix". You can now continue with these answers in mind.`
	if page.Items[1].Tool.name() != "ask_user_question" || page.Items[1].Tool.vals["result"] != wantR1 {
		t.Fatalf("item1 name=%q result=%q", page.Items[1].Tool.name(), page.Items[1].Tool.vals["result"])
	}
	if page.Items[2].Tool.vals["result"] != "The user did not answer the questions." {
		t.Fatalf("item2 result=%q", page.Items[2].Tool.vals["result"])
	}
	if page.Items[3].Tool.vals["result"] != "Ask input was cancelled" || page.Items[3].Tool.vals["is_error"] != true {
		t.Fatalf("item3 result=%q is_error=%v", page.Items[3].Tool.vals["result"], page.Items[3].Tool.vals["is_error"])
	}

	// Live streaming ask call via ParsePiLive.
	liveMsg := obj(
		"role", "assistant",
		"timestamp", float64(1765879240000),
		"content", []any{
			obj("type", "toolCall", "id", "c5", "name", "ask", "arguments", obj("html", "<form><fieldset><legend>Deploy?</legend><label><input type=\"radio\" name=\"d\" value=\"yes\"> Ship it</label></fieldset></form>")),
		},
	)
	live := tr.ParsePiLive(liveMsg)
	if len(live) != 1 || !live[0].Streaming || live[0].Tool.name() != "ask_user_question" {
		t.Fatalf("live=%+v", live)
	}
	liveQs, _ := get(live[0].Tool.vals["input"], "questions").([]any)
	if len(liveQs) != 1 || get(liveQs[0], "question") != "Deploy?" {
		t.Fatalf("live input=%s", jsonx.MarshalString(live[0].Tool.vals["input"]))
	}
}
