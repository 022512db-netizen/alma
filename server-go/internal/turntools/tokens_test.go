package turntools

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// The token table must be recorded against the catalog's definitions: a
// regenerated builtin_tools.json without a regenerated
// builtin_tool_tokens.json (server-go/scripts/gen-tool-tokens.sh) fails here.
func TestBuiltinTokensMatchCatalog(t *testing.T) {
	for _, k := range builtins.keys {
		tok, ok := BuiltinTokens(k)
		if !ok {
			t.Fatalf("%s: no token entry for the catalog's definition (table digest %q, catalog %q); run gen-tool-tokens.sh", k, builtinTokens[k].Digest, builtins.digests[k])
		}
		if tok.Name != builtins.defs[k].Name || tok.Units <= len(tok.Name)+3 || tok.CJK < 0 {
			t.Fatalf("%s: %+v", k, tok)
		}
	}
	if len(builtinTokens) != len(builtins.keys) {
		t.Fatalf("table has %d entries, catalog %d", len(builtinTokens), len(builtins.keys))
	}
	// A stale entry is never used.
	saved := builtinTokens["Bash"]
	defer func() { builtinTokens["Bash"] = saved }()
	stale := saved
	stale.Digest = "0000000000000000"
	builtinTokens["Bash"] = stale
	if _, ok := BuiltinTokens("Bash"); ok {
		t.Fatal("stale entry used")
	}
}

func TestMatchBuiltin(t *testing.T) {
	clone := func(key string) *Def {
		d, _ := Builtin(key)
		c := *d
		return &c
	}
	if k := MatchBuiltin("Bash", clone("Bash")); k != "Bash" {
		t.Fatalf("Bash = %q", k)
	}
	if k := MatchBuiltin("Edit", clone("Edit")); k != "Edit" {
		t.Fatalf("Edit = %q", k)
	}
	if k := MatchBuiltin("Edit", clone(HashlineEditKey)); k != HashlineEditKey {
		t.Fatalf("hashline Edit = %q", k)
	}
	// The wire's schema is compacted again on the way: whitespace does not matter.
	d := clone("Grep")
	var ind bytes.Buffer
	if err := json.Indent(&ind, d.InputSchema, "", "  "); err != nil {
		t.Fatal(err)
	}
	d.InputSchema = ind.Bytes()
	if k := MatchBuiltin("Grep", d); k != "Grep" {
		t.Fatalf("indented Grep = %q", k)
	}
	d = clone("Grep")
	desc := *d.Description + " (platform)"
	d.Description = &desc
	if k := MatchBuiltin("Grep", d); k != "" {
		t.Fatalf("other description = %q", k)
	}
	d = clone("Grep")
	d.Name = "grep2"
	if k := MatchBuiltin("grep2", d); k != "" {
		t.Fatalf("other name = %q", k)
	}
	if k := MatchBuiltin("Glob", clone("Grep")); k != "" {
		t.Fatalf("Grep under Glob = %q", k)
	}
}

func TestRunScriptTokens(t *testing.T) {
	if runScriptFrame.Digest == "" || runScriptFrame.Units <= 0 {
		t.Fatalf("no run_script frame: %+v", runScriptFrame)
	}
	saved := runScriptFrame
	defer func() { runScriptFrame = saved }()
	runScriptFrame.Digest = Digest([]byte(`{"type":"object","properties":{}}`))
	if f, ok := RunScriptTokens([]byte("{ \"type\": \"object\",\n \"properties\": {} }")); !ok || f != runScriptFrame {
		t.Fatalf("recorded schema = %+v %v", f, ok)
	}
	for _, s := range []string{`{"properties":{},"type":"object"}`, `{"type":"object"}`, ``, `{`} {
		if _, ok := RunScriptTokens([]byte(s)); ok {
			t.Fatalf("%q priced as recorded", s)
		}
	}
}

// TestRunScriptDef: Go's buildDescription gives Node's text for the
// recorded siblings (past the 60-name preview, with the denylist), and the
// schema is the one priced.
func TestRunScriptDef(t *testing.T) {
	w := runScriptWire
	if w == nil || len(w.Siblings) < 61 {
		t.Fatalf("no runScriptWire sample: %+v", w)
	}
	d, ok := RunScriptDef(w.Siblings)
	if !ok {
		t.Fatal("RunScriptDef: not as recorded")
	}
	if *d.Description != w.Description {
		t.Fatalf("description differs from Node's:\n%s\n---\n%s", *d.Description, w.Description)
	}
	if _, ok := RunScriptTokens(d.InputSchema); !ok || d.Type != "function" || d.Name != "run_script" {
		t.Fatalf("def %+v not priced as recorded", d)
	}
	if !strings.HasPrefix(PTCPreamble(), "// ===== Alma PTC preamble (injected) =====\n") {
		t.Fatalf("preamble: %q", PTCPreamble())
	}
	d, _ = RunScriptDef([]string{"Read", "Task", "Bash"})
	if !strings.Contains(*d.Description, "\nCallable tools: Read, Bash\n") || strings.Contains(*d.Description, "more —") {
		t.Fatalf("short list: %s", *d.Description)
	}
}
