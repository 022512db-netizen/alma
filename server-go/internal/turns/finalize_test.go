package turns

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

func finalizeObj(t *testing.T, s string) *jsonx.Object {
	t.Helper()
	v, err := jsonx.Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	o, ok := jsonx.AsObject(v)
	if !ok {
		t.Fatalf("%s: not an object", s)
	}
	return o
}

// The expected texts are JSON.stringify(settleUnfinishedToolPart(part, sc)).
func TestFinalizeSettleToolPart(t *testing.T) {
	for _, c := range []struct{ part, sc, want string }{
		{`{"type":"tool-Bash","toolCallId":"a","state":"input-available","input":{}}`, ``,
			`{"type":"tool-Bash","toolCallId":"a","state":"output-error","input":{},"errorText":"` + noToolResultRecorded + `"}`},
		{`{"type":"tool-Bash","toolCallId":"a","state":"input-available","output":""}`, ``,
			`{"type":"tool-Bash","toolCallId":"a","state":"output-error","errorText":"` + noToolResultRecorded + `"}`},
		{`{"type":"tool-Bash","state":"input-streaming","output":"x"}`, ``, `{"type":"tool-Bash","state":"output-available","output":"x"}`},
		{`{"type":"dynamic-tool","state":"input-available"}`, `{"output":"boom","isError":true}`,
			`{"type":"dynamic-tool","state":"output-error","errorText":"boom"}`},
		{`{"type":"dynamic-tool","state":"input-available"}`, `{"output":"","isError":true}`,
			`{"type":"dynamic-tool","state":"output-error","errorText":"Tool execution failed"}`},
		{`{"type":"tool-X","state":"input-available"}`, `{"isError":false}`, `{"type":"tool-X","state":"output-available","output":""}`},
		{`{"type":"tool-X","state":"input-available","output":1}`, `{"output":{"a":1},"isError":false}`,
			`{"type":"tool-X","state":"output-available","output":{"a":1}}`},
	} {
		var sc *jsonx.Object
		if c.sc != "" {
			sc = finalizeObj(t, c.sc)
		}
		if got := string(jsonx.Marshal(settleToolPart(finalizeObj(t, c.part), sc))); got != c.want {
			t.Errorf("%s + %s:\n got %s\nwant %s", c.part, c.sc, got, c.want)
		}
	}
}

// The expected texts are updateMessageMetadata's merge of a
// postGenMetadata-shaped object, JSON.stringify'd.
func TestFinalizeMergeMetadata(t *testing.T) {
	post := func() *jsonx.Object {
		p := jsonx.NewObject()
		p.Set("usage", []usageField{{"inputTokens", 5.0}, {"outputTokens", nil}, {"tokensPerSecond", 1.5}})
		p.Set("turnEndReason", "stop")
		return p
	}
	for _, c := range []struct{ cur, want string }{
		{``, `{"usage":{"inputTokens":5,"tokensPerSecond":1.5},"turnEndReason":"stop"}`},
		{`{"a":1,"usage":{"outputTokens":9,"x":1},"turnEndReason":"old"}`, `{"a":1,"usage":{"x":1,"inputTokens":5,"tokensPerSecond":1.5},"turnEndReason":"stop"}`},
		{`{"turnEndReason":"old","usage":null}`, `{"turnEndReason":"stop","usage":{"inputTokens":5,"tokensPerSecond":1.5}}`},
	} {
		var cur *jsonx.Object
		if c.cur != "" {
			cur = finalizeObj(t, c.cur)
		}
		m, err := mergeMessageMetadata(cur, post())
		if err != nil {
			t.Fatalf("%s: %v", c.cur, err)
		}
		// An undefined usage value drops the key: JSON.stringify leaves it out.
		if got := string(jsonx.Marshal(m)); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.cur, got, c.want)
		}
	}
	if _, err := mergeMessageMetadata(finalizeObj(t, `{"usage":"s"}`), post()); err == nil {
		t.Error("a string usage: want a decline")
	}
}

func TestFinalizeRoundAndFixed(t *testing.T) {
	for _, c := range []struct{ x, want float64 }{{2.5, 3}, {-2.5, -2}, {1.4999, 1}, {-0.4, 0}} {
		if got := mathRound(c.x); got != c.want {
			t.Errorf("Math.round(%v) = %v, want %v", c.x, got, c.want)
		}
	}
	// (30/(1234/1000)).toFixed(2), 1.005.toFixed(2), (2/3).toFixed(2)
	for _, c := range []struct {
		x    float64
		want string
	}{{30 / 1.234, "24.31"}, {1.005, "1.00"}, {2.0 / 3, "0.67"}} {
		if got := jsToFixed(c.x, 2); got != c.want {
			t.Errorf("toFixed(%v) = %s, want %s", c.x, got, c.want)
		}
	}
}

// loadedTools sits after the selections and before turnEndReason, as
// finalizeTurn assigns them (Object.assign order is the stored key order).
func TestFinalizePostGenLoadedTools(t *testing.T) {
	zero, reason := 0.0, "stop"
	resp := &nodebridge.TurnFinalizeResponse{PerfOffsetMs: &zero, GenerationRequestedAt: &zero}
	sel := finalizeObj(t, `{"autoSelectedTools":["Grep"],"usedMemories":[]}`)
	o := &nodebridge.TurnOutcome{LoadedTools: []string{"ToolSearch", "Grep", "WebFetch"}, TurnEndReason: &reason}
	post, err := (&turn{}).postGenMetadata(o, resp, sel)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(jsonx.Marshal(post)), `{"autoSelectedTools":["Grep"],"usedMemories":[],"loadedTools":["ToolSearch","Grep","WebFetch"],"turnEndReason":"stop"}`; got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	o.LoadedTools = nil
	post, _ = (&turn{}).postGenMetadata(o, resp, sel)
	if got := string(jsonx.Marshal(post)); strings.Contains(got, "loadedTools") {
		t.Fatalf("no loaded tools: %s", got)
	}
}
