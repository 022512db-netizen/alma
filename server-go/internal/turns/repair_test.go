package turns

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
)

// Schemas as zod-to-JSON-schema renders the Node tools' input schemas.
const (
	grepSchema     = `{"type":"object","properties":{"pattern":{"type":"string"},"path":{"type":"string"},"head_limit":{"type":"number"},"offset":{"type":"number"},"output_mode":{"type":"string","enum":["content","files_with_matches","count"]}},"required":["pattern"]}`
	globSchema     = `{"type":"object","properties":{"pattern":{"type":"string"},"path":{"type":"string"},"limit":{"type":"number"}},"required":["pattern"]}`
	readSchema     = `{"type":"object","properties":{"file_path":{"type":"string"},"offset":{"type":"integer"},"limit":{"type":"integer"}},"required":["file_path"]}`
	webFetchSchema = `{"type":"object","properties":{"url":{"type":"string"},"prompt":{"type":"string"}},"required":["url","prompt"]}`
	flagSchema     = `{"type":"object","properties":{"flag":{"type":"boolean"},"mode":{"type":"string","enum":["content","count"]}}}`
)

func schemaOf(t *testing.T, s string) any {
	t.Helper()
	v, err := jsjson.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func healed(t *testing.T, schema, toolName, raw string) (string, bool, []string) {
	t.Helper()
	in, changed, notes, err := healToolInput(schemaOf(t, schema), raw, toolName)
	if err != nil {
		t.Fatal(err)
	}
	return jsjson.MarshalString(in), changed, notes
}

// The cases of electron/tools/toolCallRepair.test.ts.
func TestHealToolInput(t *testing.T) {
	cases := []struct {
		name, schema, tool, raw, want string
		changed                       bool
	}{
		{"grep numbers", grepSchema, "Grep", `{"pattern":"foo","head_limit":"50","offset":"10"}`, `{"pattern":"foo","head_limit":50,"offset":10}`, true},
		{"glob renames", globSchema, "Glob", `{"glob_pattern":"**/*.ts","target_directory":"src","limit":"5"}`, `{"limit":5,"pattern":"**/*.ts","path":"src"}`, true},
		{"read path", readSchema, "Read", `{"path":"/tmp/a.ts","offset":"5","limit":"100"}`, `{"offset":5,"limit":100,"file_path":"/tmp/a.ts"}`, true},
		{"valid key kept", grepSchema, "Grep", `{"pattern":"foo","path":"src"}`, `{"pattern":"foo","path":"src"}`, false},
		{"no overwrite", readSchema, "Read", `{"file_path":"/real.ts","path":"/wrong.ts"}`, `{"file_path":"/real.ts","path":"/wrong.ts"}`, false},
		{"camelCase", readSchema, "Read", `{"filePath":"/tmp/a.ts"}`, `{"file_path":"/tmp/a.ts"}`, true},
		{"bool and enum", flagSchema, "", `{"flag":"true","mode":"Content"}`, `{"flag":true,"mode":"content"}`, true},
		{"non-numeric", grepSchema, "Grep", `{"pattern":"foo","head_limit":"lots"}`, `{"pattern":"foo","head_limit":"lots"}`, false},
		{"empty", grepSchema, "Grep", ``, `{}`, true},
		{"nothing to heal", readSchema, "Read", `{"file_path":"/tmp/a.ts","offset":1}`, `{"file_path":"/tmp/a.ts","offset":1}`, false},
	}
	for _, c := range cases {
		got, changed, _ := healed(t, c.schema, c.tool, c.raw)
		if changed != c.changed || !sameObject(t, got, c.want) {
			t.Errorf("%s: got %s changed=%v, want %s changed=%v", c.name, got, changed, c.want, c.changed)
		}
	}
	got, changed, notes := healed(t, webFetchSchema, "WebFetch", `{"url":"https://example.com"}`)
	in, _ := jsjson.DecodeString(got)
	p, _ := in.(*jsjson.Object).Get("prompt")
	if s, _ := p.(string); !changed || s == "" || !strings.Contains(strings.Join(notes, ";"), "prompt") {
		t.Errorf("webfetch fallback: %s %v %v", got, changed, notes)
	}
}

// sameObject compares key sets and values, ignoring order.
func sameObject(t *testing.T, a, b string) bool {
	t.Helper()
	va, _ := jsjson.DecodeString(a)
	vb, _ := jsjson.DecodeString(b)
	oa, _ := va.(*jsjson.Object)
	ob, _ := vb.(*jsjson.Object)
	if oa == nil || ob == nil || len(oa.Keys()) != len(ob.Keys()) {
		return false
	}
	for _, k := range oa.Keys() {
		x, _ := oa.Get(k)
		y, ok := ob.Get(k)
		if !ok || jsjson.MarshalString(x) != jsjson.MarshalString(y) {
			return false
		}
	}
	return true
}

func TestResolveToolName(t *testing.T) {
	available := []string{"Read", "Write", "Grep", "Glob", "WebFetch", "Bash"}
	for req, want := range map[string]string{
		"grep": "Grep", "web_fetch": "WebFetch", "webfetch": "WebFetch",
		"default_api:Read": "Read", "functions.web_fetch": "WebFetch", "default_api:Nope": "",
		"read_file": "Read", "fetch": "WebFetch", "shell": "Bash", "LaunchMissiles": "",
	} {
		got, err := resolveToolName(req, available)
		if err != nil || got != want {
			t.Errorf("resolveToolName(%q) = %q, %v; want %q", req, got, err, want)
		}
	}
	// Node's alias table is a plain object: "constructor" finds
	// Object.prototype.constructor and the repair throws (-> null).
	if _, err := resolveToolName("constructor", available); err == nil {
		t.Error("constructor: want the alias-lookup error")
	}
}

func TestRepairToolCall(t *testing.T) {
	schemas := map[string]string{"Read": readSchema, "Grep": grepSchema}
	opts := func(name, input string, err error) ai.RepairToolCallOptions {
		return ai.RepairToolCallOptions{
			ToolCall:    provider.StreamPart{Type: "tool-call", ToolCallID: "call_1", ToolName: name, Input: input},
			InputSchema: func(n string) any { return schemaOf(t, schemas[n]) },
			Error:       err,
		}
	}
	invalid := &ai.InvalidToolInputError{ToolName: "Read"}
	got, err := repairToolCall(opts("Read", `{"path":"/tmp/a.ts","offset":"5"}`, invalid))
	if err != nil || got == nil || !sameObject(t, got.Input, `{"file_path":"/tmp/a.ts","offset":5}`) || got.ToolCallID != "call_1" {
		t.Fatalf("repair = %+v, %v", got, err)
	}
	if got, err := repairToolCall(opts("Grep", `{"head_limit":"lots"}`, invalid)); got != nil || err != nil {
		t.Fatalf("unrepairable = %+v, %v", got, err)
	}
}
