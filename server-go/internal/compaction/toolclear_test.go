package compaction

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func estASCII(s string) int { return (jsLen(s) + 3) / 4 }

func tcToolPart(id string, output any) *jsonx.Object {
	p := jsonx.NewObject()
	p.Set("type", "tool-Bash")
	p.Set("toolCallId", id)
	p.Set("state", "output-available")
	p.Set("output", output)
	return p
}

// tcTurn is tool-output-clearing.test.ts agentTurn: a user row and one
// assistant row with n tool calls returning size chars each.
func tcTurn(n, size int) []any {
	var parts []any
	for i := 0; i < n; i++ {
		step := jsonx.NewObject()
		step.Set("type", "step-start")
		parts = append(parts, step, tcToolPart("c"+strconv.Itoa(i), strings.Repeat(string(rune('a'+i%26)), size)))
	}
	done := jsonx.NewObject()
	done.Set("type", "text")
	done.Set("text", "done")
	parts = append(parts, done)
	u := jsonx.NewObject()
	u.Set("id", "u1")
	u.Set("role", "user")
	a := jsonx.NewObject()
	a.Set("id", "a1")
	a.Set("role", "assistant")
	a.Set("parts", parts)
	return []any{u, a}
}

func TestPlanClearing(t *testing.T) {
	entries := func(n, tokens int) []clearEntry {
		out := make([]clearEntry, n)
		for i := range out {
			out[i] = clearEntry{id: "c" + strconv.Itoa(i), tokens: tokens, clearable: true}
		}
		return out
	}
	if th, cl, _ := planClearing(entries(10, 2000), 5000); th != "c6" || len(cl) != 7 {
		t.Fatalf("through %q, %d cleared", th, len(cl))
	}
	if th, _, _ := planClearing(entries(3, 50000), 1); th != "" {
		t.Fatalf("the last three stay: %q", th)
	}
	if th, _, _ := planClearing(entries(4, 50000), 1); th != "c0" {
		t.Fatalf("through %q", th)
	}
	if th, _, _ := planClearing(entries(6, 500), 1); th != "" {
		t.Fatalf("small saving: %q", th)
	}
	e := entries(8, 5000)
	e[4].clearable = false
	if th, _, _ := planClearing(e, 1); th != "c3" {
		t.Fatalf("through %q", th)
	}
	if !math.IsInf(ToolOutputProtectTokens(0), 1) || ToolOutputProtectTokens(1e6) != 40000 {
		t.Fatal("protect tokens")
	}
	if th, _, _ := planClearing(entries(50, 5000), math.Inf(1)); th != "" {
		t.Fatal("no budget clears nothing")
	}
}

func TestClearOldUIToolOutputs(t *testing.T) {
	msgs := tcTurn(12, 20000)
	a := msgs[1].(*jsonx.Object)
	parts := a.Val("parts").([]any)
	a.Set("parts", append([]any{parts[0], tcToolPart("small", "ok")}, parts[1:]...))
	out := ClearOldUIToolOutputs(msgs, 10000, estASCII)
	if out.Through != "c8" {
		t.Fatalf("through %q", out.Through)
	}
	outputs := map[string]any{}
	for _, p := range out.Messages[1].(*jsonx.Object).Val("parts").([]any) {
		o := p.(*jsonx.Object)
		if id, ok := o.Val("toolCallId").(string); ok {
			outputs[id] = o.Val("output")
		}
	}
	if outputs["small"] != "ok" || outputs["c0"] != ClearedToolOutputNote(20000, "c0") || outputs["c8"] != ClearedToolOutputNote(20000, "c8") || outputs["c9"] != strings.Repeat("j", 20000) {
		t.Fatalf("outputs %v", outputs["c0"])
	}
	if n := len(out.Originals[0].(*jsonx.Object).Val("parts").([]any)); n != 9 {
		t.Fatalf("%d originals", n)
	}
	if a.Val("parts").([]any)[2].(*jsonx.Object).Val("output") != strings.Repeat("a", 20000) {
		t.Fatal("input changed")
	}
	// What the view makes of the persisted boundary.
	fresh := tcTurn(12, 20000)
	c := ClearOldUIToolOutputs(fresh, 10000, estASCII)
	ps := [][]any{nil, fresh[1].(*jsonx.Object).Val("parts").([]any)}
	applied := ApplyToolOutputsCleared(ps, c.Through)
	if jsonx.MarshalString(applied[1]) != jsonx.MarshalString(c.Messages[1].(*jsonx.Object).Val("parts")) {
		t.Fatal("view differs from the clearing")
	}
	if got := ApplyToolOutputsCleared(ps, "gone"); &got[1][0] != &ps[1][0] {
		t.Fatal("unknown boundary changed parts")
	}
}

func TestClearOldUIToolOutputsKeepsImages(t *testing.T) {
	msgs := tcTurn(10, 20000)
	img := jsonx.NewObject()
	img.Set("content", strings.Repeat("x", 20000))
	img.Set("image_base64", "AAAA")
	msgs[1].(*jsonx.Object).Val("parts").([]any)[1].(*jsonx.Object).Set("output", img)
	out := ClearOldUIToolOutputs(msgs, 10000, estASCII)
	got := out.Messages[1].(*jsonx.Object).Val("parts").([]any)[1].(*jsonx.Object).Val("output")
	if o, ok := got.(*jsonx.Object); !ok || o.Val("image_base64") != "AAAA" {
		t.Fatal("image cleared")
	}
}

func TestClearOldModelToolOutputs(t *testing.T) {
	user := jsonx.NewObject()
	user.Set("role", "user")
	user.Set("content", "go")
	msgs := []any{user}
	for i := 0; i < 10; i++ {
		id := "c" + strconv.Itoa(i)
		call := jsonx.NewObject()
		call.Set("type", "tool-call")
		call.Set("toolCallId", id)
		am := jsonx.NewObject()
		am.Set("role", "assistant")
		am.Set("content", []any{call})
		out := jsonx.NewObject()
		out.Set("type", "text")
		out.Set("value", strings.Repeat("x", 20000))
		res := jsonx.NewObject()
		res.Set("type", "tool-result")
		res.Set("toolCallId", id)
		res.Set("toolName", "Bash")
		res.Set("output", out)
		tm := jsonx.NewObject()
		tm.Set("role", "tool")
		tm.Set("content", []any{res})
		msgs = append(msgs, am, tm)
	}
	c := ClearOldModelToolOutputs(msgs, 10000, estASCII)
	if c.Through != "c6" || len(c.Originals) != 7 {
		t.Fatalf("through %q, %d originals", c.Through, len(c.Originals))
	}
	result := func(i int) *jsonx.Object {
		return c.Messages[2+2*i].(*jsonx.Object).Val("content").([]any)[0].(*jsonx.Object)
	}
	if got := jsonx.MarshalString(result(0).Val("output")); got != `{"type":"text","value":`+jsonx.MarshalString(ClearedToolOutputNote(20000, "c0"))+`}` {
		t.Fatalf("c0 %s", got)
	}
	if result(7).Val("output").(*jsonx.Object).Val("value") != strings.Repeat("x", 20000) {
		t.Fatal("c7 cleared")
	}
}
