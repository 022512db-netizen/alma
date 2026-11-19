// Package turntools builds a Go-driven turn's tool set
// (go-bridge(turntools)): the built-in tool definitions Node's prepare used
// to send, from a catalog recorded from Node.
//
// builtin_tools.json is what toolSchemas (electron/go-turn-bridge.ts) puts on
// the prepare wire for every builtInTools entry after normalizeToolSchemas,
// in builtInTools order, plus the hashline Edit. electron/turn-tools.golden.test.ts
// records it (TURN_TOOLS_GOLDEN_UPDATE=1) and fails when Node's live
// definitions drift from it.
package turntools

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

//go:embed builtin_tools.json
var builtinJSON []byte

// BuiltinEnv is put in Node's env so a Go-driven prepare sends built-in
// tools by catalog key: "<key>:<digest>,..." (see Digest).
const BuiltinEnv = "ALMA_GO_TURN_TOOLS_BUILTIN"

// HashlineEditKey is the catalog key of the hashline Edit tool (sent under
// the name Edit).
const HashlineEditKey = "EditHashline"

// Def is one tool definition as prepare's wire carries it.
type Def struct {
	Name            string          `json:"name"`
	Type            string          `json:"type"`
	Description     *string         `json:"description,omitempty"`
	InputSchema     json.RawMessage `json:"inputSchema"`
	ID              string          `json:"id,omitempty"`
	Args            json.RawMessage `json:"args,omitempty"`
	Strict          *bool           `json:"strict,omitempty"`
	ProviderOptions json.RawMessage `json:"providerOptions,omitempty"`
}

type catalog struct {
	order   []string
	keys    []string // order, then HashlineEditKey
	defs    map[string]*Def
	digests map[string]string
}

// Digest is turn-tools.ts catalogDigest: the first 16 hex digits of the
// sha256 of an entry's compact JSON (JSON.stringify's bytes).
func Digest(compact []byte) string {
	sum := sha256.Sum256(compact)
	return hex.EncodeToString(sum[:])[:16]
}

var builtins = mustLoad(builtinJSON)

func mustLoad(b []byte) *catalog {
	c, err := load(b)
	if err != nil {
		panic(err)
	}
	return c
}

func load(b []byte) (*catalog, error) {
	var raw struct {
		Tools        []json.RawMessage `json:"tools"`
		HashlineEdit json.RawMessage   `json:"hashlineEdit"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, fmt.Errorf("turntools: builtin_tools.json: %w", err)
	}
	if len(raw.HashlineEdit) == 0 {
		return nil, fmt.Errorf("turntools: builtin_tools.json: no hashlineEdit")
	}
	c := &catalog{defs: map[string]*Def{}, digests: map[string]string{}}
	add := func(key string, entry json.RawMessage) (*Def, error) {
		var compact bytes.Buffer
		if err := json.Compact(&compact, entry); err != nil {
			return nil, fmt.Errorf("turntools: %s: %w", key, err)
		}
		var d *Def
		if err := json.Unmarshal(compact.Bytes(), &d); err != nil || d == nil {
			return nil, fmt.Errorf("turntools: %s: %v", key, err)
		}
		if key == "" {
			key = d.Name
		}
		if key == "" {
			return nil, fmt.Errorf("turntools: an entry without a name")
		}
		for _, r := range []*json.RawMessage{&d.InputSchema, &d.Args, &d.ProviderOptions} {
			if len(*r) == 0 {
				continue
			}
			var buf bytes.Buffer
			if err := json.Compact(&buf, *r); err != nil {
				return nil, fmt.Errorf("turntools: %s: %w", key, err)
			}
			*r = buf.Bytes()
		}
		if _, dup := c.defs[key]; dup {
			return nil, fmt.Errorf("turntools: duplicate %s", key)
		}
		c.defs[key] = d
		c.digests[key] = Digest(compact.Bytes())
		c.keys = append(c.keys, key)
		return d, nil
	}
	for _, e := range raw.Tools {
		d, err := add("", e)
		if err != nil {
			return nil, err
		}
		c.order = append(c.order, d.Name)
	}
	if _, err := add(HashlineEditKey, raw.HashlineEdit); err != nil {
		return nil, err
	}
	return c, nil
}

// Builtin returns the catalog definition for a key (a builtInTools name or
// HashlineEditKey).
func Builtin(key string) (*Def, bool) {
	d, ok := builtins.defs[key]
	return d, ok
}

// BuiltinNames is builtInTools' order.
func BuiltinNames() []string { return append([]string(nil), builtins.order...) }

// BuiltinChildEnv tells the Node child that Go fills in a Go-driven turn's
// built-in tool definitions; ALMA_NODE_TURN_TOOLS_BUILTIN=1 keeps them in
// Node's prepare.
func BuiltinChildEnv(env []string) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, BuiltinEnv+"=") {
			out = append(out, kv)
		}
	}
	if os.Getenv("ALMA_NODE_TURN_TOOLS_BUILTIN") != "1" {
		out = append(out, BuiltinEnv+"="+builtins.envValue())
	}
	return out
}

func (c *catalog) envValue() string {
	parts := make([]string, len(c.keys))
	for i, k := range c.keys {
		parts[i] = k + ":" + c.digests[k]
	}
	return strings.Join(parts, ",")
}
