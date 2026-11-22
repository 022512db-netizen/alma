package turntools

// G7 step 2 (PLAN.md "G7"): what a built-in tool adds to Node's
// toolDefinitionTokens. Node prices JSON.stringify of the AI SDK tool
// objects (schema wrappers, zod output schemas), whose bytes Go cannot
// rebuild, so builtin_tool_tokens.json records, per catalog key, the entry
// compactOverheadForWire (electron/go-turn-bridge.ts) computes: the UTF-16
// length of `"name":<JSON>` and its CJK characters, with the catalog digest
// of the definition it was recorded against.
// electron/turn-tool-tokens.golden.test.ts records it
// (server-go/scripts/gen-tool-tokens.sh) and fails when Node's tools price
// otherwise; TestBuiltinTokensMatchCatalog fails when builtin_tools.json
// moved on without it.

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
)

//go:embed builtin_tool_tokens.json
var builtinTokensJSON []byte

// ToolTokens is one built-in tool's entry in compactOverheadForWire's tools.
type ToolTokens struct {
	Name   string `json:"name"`
	Digest string `json:"digest"`
	Units  int    `json:"units"`
	CJK    int    `json:"cjk"`
}

// RunScriptFrame is run_script's entry (tools/ptcExecutorTool.ts) less its
// description's JSON string, which lists the turn's other tools; Digest is
// that of the input schema it was recorded against (compact, as
// JSON.stringify writes it).
type RunScriptFrame struct {
	Digest string `json:"digest"`
	Units  int    `json:"units"`
	CJK    int    `json:"cjk"`
}

var builtinTokens, runScriptFrame = mustLoadTokens(builtinTokensJSON)

func mustLoadTokens(b []byte) (map[string]ToolTokens, RunScriptFrame) {
	var raw struct {
		Tools     map[string]ToolTokens `json:"tools"`
		RunScript RunScriptFrame        `json:"runScript"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		panic(fmt.Errorf("turntools: builtin_tool_tokens.json: %w", err))
	}
	return raw.Tools, raw.RunScript
}

// RunScriptTokens is run_script's frame when inputSchema (as the prepare wire
// has it) is the schema it was recorded against.
func RunScriptTokens(inputSchema json.RawMessage) (RunScriptFrame, bool) {
	var compact bytes.Buffer
	if runScriptFrame.Digest == "" || json.Compact(&compact, inputSchema) != nil || Digest(compact.Bytes()) != runScriptFrame.Digest {
		return RunScriptFrame{}, false
	}
	return runScriptFrame, true
}

// BuiltinTokens is the recorded entry for a catalog key, only while it was
// recorded against the catalog's current definition.
func BuiltinTokens(key string) (ToolTokens, bool) {
	t, ok := builtinTokens[key]
	if !ok || t.Digest == "" || t.Digest != builtins.digests[key] {
		return ToolTokens{}, false
	}
	return t, true
}

// MatchBuiltin is the catalog key whose definition a tool named name carries
// exactly (def as the prepare wire has it after FillBuiltinTools), or "".
// Edit matches the str_replace tool or, as HashlineEditKey, the hashline one.
func MatchBuiltin(name string, def *Def) string {
	keys := []string{name}
	if name == "Edit" {
		keys = append(keys, HashlineEditKey)
	}
	got, err := defJSON(def)
	if err != nil {
		return ""
	}
	for _, k := range keys {
		d, ok := builtins.defs[k]
		if !ok || d.Name != name {
			continue
		}
		if have, err := defJSON(d); err == nil && bytes.Equal(have, got) {
			return k
		}
	}
	return ""
}

// defJSON is a definition's compact JSON (RawMessage fields compacted); the
// wire's description is a string, "" when the entry had none.
func defJSON(d *Def) ([]byte, error) {
	c := *d
	if c.Description != nil && *c.Description == "" {
		c.Description = nil
	}
	return json.Marshal(&c)
}
