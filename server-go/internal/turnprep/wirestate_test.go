package turnprep

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/turntools"
)

func TestWireStateCopy(t *testing.T) {
	resetWireStates()
	defer resetWireStates()
	if r := WireRatioFor("t", nil); r != 1 {
		t.Fatalf("no state, no row: %v", r)
	}
	if r := WireRatioFor("t", 0.9); r != 1 {
		t.Fatalf("a stored ratio ≤ 1 is not used: %v", r)
	}
	if r := WireRatioFor("t", 1.37); r != 1.37 {
		t.Fatalf("stored: %v", r)
	}
	RecordPresendState("t", 1.234, false, "keep")
	if r := WireRatioFor("t", 1.37); r != 1.37 || ThrashFor("t") != nil {
		t.Fatalf("not remembered: %v %v", r, ThrashFor("t"))
	}
	RecordPresendState("t", 1.236, true, "verify")
	if r := WireRatioFor("t", 1.37); r != 1.24 || ThrashFor("t") != "verify" {
		t.Fatalf("verify: %v %v", r, ThrashFor("t"))
	}
	RecordPresendState("t", 1.236, true, "suspended")
	if r := WireRatioFor("t", 1.37); r != 1.24 || ThrashFor("t") != "suspended" {
		t.Fatalf("remembered: %v %v", r, ThrashFor("t"))
	}
	RecordPresendState("t", 0, false, "keep")
	if ThrashFor("t") != "suspended" {
		t.Fatal("keep cleared the phase")
	}
	RecordPresendState("t", 0, false, "delete")
	if ThrashFor("t") != nil || WireRatioFor("t", nil) != 1.24 {
		t.Fatal("delete")
	}
	th := parseObj(t, `{"metadata":{"wireTokenRatio":1.5}}`)
	if StoredWireRatio(th) != 1.5 || StoredWireRatio(parseObj(t, `{"metadata":"{\"wireTokenRatio\":2}"}`)) != 2.0 || StoredWireRatio(nil) != nil {
		t.Fatal("StoredWireRatio")
	}
}

func TestToolDefinitionTokens(t *testing.T) {
	bash, read := filled("Bash"), filled("Read")
	// JSON.stringify({Bash, Read}) priced as estimateTokensFromText.
	b, _ := turntools.BuiltinTokens("Bash")
	r, _ := turntools.BuiltinTokens("Read")
	units, cjk := 2+b.Units+1+r.Units, b.CJK+r.CJK
	want := float64((cjk+1)/2 + (units-cjk+3)/4)
	if got, why := ToolDefinitionTokens([]nodebridge.TurnTool{bash, read}, nil); why != "" || got != want {
		t.Fatalf("all = %v %q, want %v", got, why, want)
	}
	only := []string{"Read"}
	units, cjk = 2+r.Units, r.CJK
	if got, _ := ToolDefinitionTokens([]nodebridge.TurnTool{bash, read}, &only); got != float64((cjk+1)/2+(units-cjk+3)/4) {
		t.Fatalf("active = %v", got)
	}
	none := []string{}
	if got, _ := ToolDefinitionTokens([]nodebridge.TurnTool{bash, read}, &none); got != 1 { // "{}"
		t.Fatalf("empty active set = %v", got)
	}
	if _, why := ToolDefinitionTokens(nil, nil); why == "" {
		t.Fatal("no tools priced")
	}
}

func TestPresendBuildsBorrowedFields(t *testing.T) {
	resetWireStates()
	defer resetWireStates()
	t.Setenv("ALMA_NODE_GEN_OWNER", "")
	t.Setenv("ALMA_NODE_GEN_REGISTRY", "")
	bash := filled("Bash")
	tdt, _ := ToolDefinitionTokens([]nodebridge.TurnTool{bash}, nil)
	win := 1000.0
	row := parseObj(t, `{"id":"p1","name":"P","type":"openai","apiKey":"k","baseURL":null,"apiVersion":null,"isResponseAPI":false,"useMaxCompletionTokens":true,"apiFormat":null,"enabled":true,"customHeaders":" \n"}`)
	sum, why := PresendSummary("p1", "m2", row, nil)
	if why != "" {
		t.Fatal(why)
	}
	q := &Request{ThreadID: "t1", Head: &Head{SystemPrompt: "abcd"}, Tools: []string{"Bash"},
		Compact: &Compact{Settings: parseObj(t, `{"enabled":true}`), Window: &win},
		Presend: &PresendInputs{Rows: []any{}, Model: "p1:m1", ArchiveRoot: "/a", ArchiveEnabled: true, StoredWireRatio: 1.2, Summary: sum}}
	RecordPresendState("t1", 1.31, true, "suspended")
	mk := func(tdt float64, ratio, thrash, summary string) string {
		n, _ := json.Marshal(tdt)
		f, _ := json.Marshal(tdt + 1)
		return `{"decide":{"threadId":"t1","rows":[],"systemPrompt":"abcd","toolDefinitionTokens":` + string(n) + `,"fixedOverheadTokens":` + string(f) +
			`,"contextWindow":1000,"threshold":80,"configuredKeepRecentMessages":4,"wireRatio":` + ratio + `,"thrash":` + thrash + `},` +
			`"summary":` + summary + `,"archive":{"root":"/a","enabled":true},"model":"p1:m1"}`
	}
	goSum := `{"providerId":"p1","modelId":"m2","provider":{"id":"p1","name":"P","type":"openai","baseURL":null,"apiVersion":null,"isResponseAPI":false,"useMaxCompletionTokens":true,"apiFormat":null,"enabled":true,"hasCustomHeaders":false}}`
	node := mk(tdt, "1.31", `"suspended"`, goSum)
	p := &nodebridge.TurnPrepareResponse{Tools: []nodebridge.TurnTool{bash}, PresendInGo: json.RawMessage(node)}
	if o := checkPresend(q, p); !o.Agrees {
		t.Fatalf("%+v", o)
	}
	// Each group, broken on Node's side, is caught; its kill switch borrows it back.
	for _, c := range []struct{ node, kill string }{
		{mk(tdt+1, "1.31", `"suspended"`, goSum), "ALMA_NODE_GEN_TOOL_TOKENS"},
		{mk(tdt, "1.3", `"suspended"`, goSum), "ALMA_NODE_GEN_WIRE_RATIO"},
		{mk(tdt, "1.31", `null`, goSum), "ALMA_NODE_GEN_PRESEND_LEFTOVERS"},
		{mk(tdt, "1.31", `"suspended"`, strings.Replace(goSum, `"m2"`, `"m3"`, 1)), "ALMA_NODE_GEN_PRESEND_LEFTOVERS"},
	} {
		p.PresendInGo = json.RawMessage(c.node)
		if o := checkPresend(q, p); o.Agrees || o.Diff == "" {
			t.Fatalf("%s: a different Node field agreed: %+v", c.kill, o)
		}
		t.Setenv(c.kill, "1")
		p.PresendInGo = json.RawMessage(c.node)
		if o := checkPresend(q, p); !o.Agrees {
			t.Fatalf("%s on: %+v", c.kill, o)
		}
		t.Setenv(c.kill, "")
	}
	t.Setenv("ALMA_NODE_GEN_OWNER", "1") // OWNER implies every group
	p.PresendInGo = json.RawMessage(mk(tdt+1, "1.3", `null`, `{"x":1}`))
	if o := checkPresend(q, p); !o.Agrees {
		t.Fatalf("OWNER: %+v", o)
	}
}

func TestCheckOverhead(t *testing.T) {
	t.Setenv("ALMA_NODE_GEN_OWNER", "")
	bash := filled("Bash")
	tdt, _ := ToolDefinitionTokens([]nodebridge.TurnTool{bash}, nil)
	q := &Request{ThreadID: "t1", Head: &Head{SystemPrompt: "abcdefgh"}, Tools: []string{"Bash"}}
	rem := 2 + tdt
	p := &nodebridge.TurnPrepareResponse{Tools: []nodebridge.TurnTool{bash}, SystemTailInGo: &nodebridge.TurnSystemTail{},
		CompactOverhead: &nodebridge.CompactOverhead{SystemPromptTokens: 2, Remembered: &rem}}
	if o := checkOverhead(q, p); !o.Agrees {
		t.Fatalf("%+v", o)
	}
	other := rem + 1
	p.CompactOverhead.Remembered = &other
	if o := checkOverhead(q, p); o.Agrees || o.Diff == "" {
		t.Fatalf("%+v", o)
	}
	p.SystemTailInGo = nil
	if o := checkOverhead(q, p); o.Why != "system tail is Node's" {
		t.Fatalf("%+v", o)
	}
	_ = jsonx.NewObject
}

// A Go-only restart: Node holds a ratio and a phase Go's empty copy does
// not; the first compare seeds Go's, later ones are strict.
func TestSeedWireState(t *testing.T) {
	resetWireStates()
	defer resetWireStates()
	if seedWireState("t", 1.5, 1.5, nil) {
		t.Fatal("Node's value is the stored fallback: nothing to seed")
	}
	if seedWireState("t", nil, 2.0, "suspended") {
		t.Fatal("seeded a thread Go has an entry for")
	}
	if got := WireRatioFor("t", 1.5); got != 1.5 {
		t.Fatalf("unseeded thread ratio %v", got)
	}
	if !seedWireState("u", 1.2, 1.37, "suspended") {
		t.Fatal("not seeded")
	}
	if got, ph := WireRatioFor("u", 1.2), ThrashFor("u"); got != 1.37 || ph != "suspended" {
		t.Fatalf("seeded copy %v %v", got, ph)
	}
	RecordPresendState("v", 1.1, true, "keep")
	if seedWireState("v", nil, 3.0, nil) || WireRatioFor("v", nil) != 1.1 {
		t.Fatal("a recorded thread was seeded")
	}
	ForgetWireStates()
	if WireRatioFor("u", nil) != 1 || ThrashFor("u") != nil {
		t.Fatal("bridge down kept Go's copy")
	}
}

func TestWireStateSuspendedBaseline(t *testing.T) {
	resetWireStates()
	defer resetWireStates()

	RecordPresendStateWithBaseline("tb", 1.25, true, "suspended", 180_000)
	if ThrashFor("tb") != "suspended" || ThrashSuspendedAtFor("tb") != 180_000 {
		t.Fatalf("suspended baseline: %v @ %v", ThrashFor("tb"), ThrashSuspendedAtFor("tb"))
	}
	// keep preserves the existing phase and baseline.
	RecordPresendStateWithBaseline("tb", 0, false, "keep", 0)
	if ThrashFor("tb") != "suspended" || ThrashSuspendedAtFor("tb") != 180_000 {
		t.Fatalf("keep lost baseline: %v @ %v", ThrashFor("tb"), ThrashSuspendedAtFor("tb"))
	}
	// verify clears suspended baseline.
	RecordPresendStateWithBaseline("tb", 0, false, "verify", 0)
	if ThrashFor("tb") != "verify" || ThrashSuspendedAtFor("tb") != 0 {
		t.Fatalf("verify kept baseline: %v @ %v", ThrashFor("tb"), ThrashSuspendedAtFor("tb"))
	}
	// delete clears phase and baseline.
	RecordPresendStateWithBaseline("tb", 0, false, "suspended", 210_000)
	RecordPresendStateWithBaseline("tb", 0, false, "delete", 0)
	if ThrashFor("tb") != nil || ThrashSuspendedAtFor("tb") != 0 {
		t.Fatalf("delete kept state: %v @ %v", ThrashFor("tb"), ThrashSuspendedAtFor("tb"))
	}

	// seedWireState seeds baseline from Node when Go has no entry yet.
	if !seedWireState("ts", 1.0, 1.0, "suspended", 192_000.0) {
		t.Fatal("expected seedWireState to seed suspended baseline")
	}
	if ThrashFor("ts") != "suspended" || ThrashSuspendedAtFor("ts") != 192_000 {
		t.Fatalf("seeded baseline: %v @ %v", ThrashFor("ts"), ThrashSuspendedAtFor("ts"))
	}

	// checkPresend includes thrashSuspendedAtTokens in decide and agrees with Node.
	t.Setenv("ALMA_NODE_GEN_OWNER", "")
	t.Setenv("ALMA_NODE_GEN_REGISTRY", "")
	bash := filled("Bash")
	tdt, _ := ToolDefinitionTokens([]nodebridge.TurnTool{bash}, nil)
	win := 272_000.0
	row := parseObj(t, `{"id":"p1","name":"P","type":"openai","apiKey":"k","baseURL":null,"apiVersion":null,"isResponseAPI":false,"useMaxCompletionTokens":true,"apiFormat":null,"enabled":true,"customHeaders":" \n"}`)
	sum, why := PresendSummary("p1", "m2", row, nil)
	if why != "" {
		t.Fatal(why)
	}
	q := &Request{ThreadID: "ts", Head: &Head{SystemPrompt: "abcd"}, Tools: []string{"Bash"},
		Compact: &Compact{Settings: parseObj(t, `{"enabled":true,"threshold":65}`), Window: &win},
		Presend: &PresendInputs{Rows: []any{}, Model: "p1:m1", ArchiveRoot: "/a", ArchiveEnabled: true, Summary: sum}}
	n, _ := json.Marshal(tdt)
	f, _ := json.Marshal(tdt + 1)
	goSum := `{"providerId":"p1","modelId":"m2","provider":{"id":"p1","name":"P","type":"openai","baseURL":null,"apiVersion":null,"isResponseAPI":false,"useMaxCompletionTokens":true,"apiFormat":null,"enabled":true,"hasCustomHeaders":false}}`
	node := `{"decide":{"threadId":"ts","rows":[],"systemPrompt":"abcd","toolDefinitionTokens":` + string(n) + `,"fixedOverheadTokens":` + string(f) +
		`,"contextWindow":272000,"threshold":65,"configuredKeepRecentMessages":4,"wireRatio":1,"thrash":"suspended","thrashSuspendedAtTokens":192000},` +
		`"summary":` + goSum + `,"archive":{"root":"/a","enabled":true},"model":"p1:m1"}`
	p := &nodebridge.TurnPrepareResponse{Tools: []nodebridge.TurnTool{bash}, PresendInGo: json.RawMessage(node)}
	if o := checkPresend(q, p); !o.Agrees {
		t.Fatalf("expected checkPresend with suspended baseline to agree: %+v", o)
	}
}
