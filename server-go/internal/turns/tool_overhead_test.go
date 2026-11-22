package turns

import (
	"bytes"
	"log"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/turntools"
)

func TestGoToolOverhead(t *testing.T) {
	var buf bytes.Buffer
	saved := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(saved)
	bash, _ := turntools.BuiltinTokens("Bash")
	read, _ := turntools.BuiltinTokens("Read")
	tools := []nodebridge.TurnTool{{Name: "Bash", Builtin: "Bash"}, {Name: "Read", Builtin: "Read"}}
	prep := func(node [][]any) *nodebridge.TurnPrepareResponse {
		return &nodebridge.TurnPrepareResponse{ThreadID: "th", Tools: tools, CompactOverhead: &nodebridge.CompactOverhead{Tools: &node}}
	}
	agree := [][]any{{"Bash", float64(bash.Units), 0.0}, {"Read", float64(read.Units), 0.0}}
	got := goToolOverhead(prep(agree))
	if len(got) != 2 || got[0] != (overheadTool{"Bash", bash.Units, 0}) || !strings.Contains(buf.String(), "[GoPrepare] thread th: tool overhead agrees with Go (2 tools)") {
		t.Fatalf("agree: %v %s", got, buf.String())
	}
	// Units differ: Go's are used, and the mismatch is logged.
	buf.Reset()
	got = goToolOverhead(prep([][]any{{"Bash", 5.0, 0.0}, {"Read", float64(read.Units), 0.0}}))
	if len(got) != 2 || got[0].units != bash.Units || !strings.Contains(buf.String(), "[GoPrepare] mismatch tool overhead, thread th: Bash go [") {
		t.Fatalf("units: %v %s", got, buf.String())
	}
	// Other names: Node's stay.
	buf.Reset()
	if got = goToolOverhead(prep([][]any{{"Bash", float64(bash.Units), 0.0}})); got != nil || !strings.Contains(buf.String(), "Read only in go") {
		t.Fatalf("names: %v %s", got, buf.String())
	}
	// A tool Go cannot price: Node's stay.
	buf.Reset()
	p := prep(agree)
	p.Tools = append(p.Tools, nodebridge.TurnTool{Name: "mcp_x", Type: "function", InputSchema: []byte(`{}`)})
	if got = goToolOverhead(p); got != nil || !strings.Contains(buf.String(), "tool overhead not priced in Go (not a catalog built-in: mcp_x)") {
		t.Fatalf("unpriced: %v %s", got, buf.String())
	}
	// No selectedTools, or the kill switch: nothing.
	buf.Reset()
	p = prep(agree)
	p.CompactOverhead.Tools = nil
	if goToolOverhead(p) != nil || buf.Len() != 0 {
		t.Fatal("no selectedTools")
	}
	for _, env := range []string{"ALMA_NODE_GEN_PREPARE", "ALMA_NODE_GEN_OWNER", "ALMA_NODE_GEN_REGISTRY"} {
		t.Run(env, func(t *testing.T) {
			t.Setenv(env, "1")
			if goToolOverhead(prep(agree)) != nil || buf.Len() != 0 {
				t.Fatal("kill switch")
			}
		})
	}
}

// The overhead model prices with Go's entries when Go priced the same tools.
func TestMidTurnCompactionPricesToolsInGo(t *testing.T) {
	bash, _ := turntools.BuiltinTokens("Bash")
	ol, cw := 8000.0, 200_000.0
	build := func(tools []nodebridge.TurnTool) *midTurnCompaction {
		node := [][]any{{"Bash", 7.0, 0.0}}
		p := compactPrepared(func(p *nodebridge.TurnPrepareResponse) {
			p.ContextWindow, p.CompactOutputLimit = &cw, &ol
			p.Tools = tools
			p.CompactOverhead = &nodebridge.CompactOverhead{SystemPromptTokens: 50, Tools: &node}
		})
		return newMidTurnCompaction(&fakeCompactBridge{}, p)
	}
	c := build([]nodebridge.TurnTool{{Name: "Bash", Builtin: "Bash"}})
	if c.overhead == nil || len(c.overhead.tools) != 1 || c.overhead.tools[0].units != bash.Units {
		t.Fatalf("go entries not used: %+v", c.overhead)
	}
	if got, want := c.overhead.tokens(nil), 50+float64((bash.CJK+1)/2+(bash.Units+2-bash.CJK+3)/4); got != want {
		t.Fatalf("tokens = %v want %v", got, want)
	}
	c = build(nil)
	if c.overhead == nil || len(c.overhead.tools) != 1 || c.overhead.tools[0].units != 7 {
		t.Fatalf("node entries not kept: %+v", c.overhead)
	}
}
