package turntools

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

func TestBuiltinCatalog(t *testing.T) {
	names := BuiltinNames()
	if len(names) < 40 || names[0] != "Bash" {
		t.Fatalf("order = %v", names)
	}
	for _, n := range append(names, HashlineEditKey) {
		d, ok := Builtin(n)
		if !ok || d.Type == "" || len(d.InputSchema) == 0 || d.InputSchema[0] != '{' {
			t.Fatalf("%s: %+v", n, d)
		}
	}
	h, _ := Builtin(HashlineEditKey)
	e, _ := Builtin("Edit")
	if h.Name != "Edit" || string(h.InputSchema) == string(e.InputSchema) {
		t.Fatalf("hashline Edit = %s %s", h.Name, h.InputSchema)
	}
	if _, ok := Builtin("run_script"); ok {
		t.Fatal("run_script is not a catalog built-in")
	}
}

func TestDigest(t *testing.T) {
	// JSON.stringify({a:1}) → sha256 prefix, as turn-tools.ts computes it.
	sum := sha256.Sum256([]byte(`{"a":1}`))
	if got, want := Digest([]byte(`{"a":1}`)), hex.EncodeToString(sum[:])[:16]; got != want || len(got) != 16 {
		t.Fatalf("Digest = %s want %s", got, want)
	}
	c, err := load([]byte(`{"tools":[{"name":"A","type":"function","inputSchema":{"type":"object"}}],"hashlineEdit":{"name":"Edit","type":"function","inputSchema":{}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if c.digests["A"] != Digest([]byte(`{"name":"A","type":"function","inputSchema":{"type":"object"}}`)) {
		t.Fatalf("digest of A = %s", c.digests["A"])
	}
	if v := c.envValue(); !strings.HasPrefix(v, "A:") || !strings.Contains(v, ","+HashlineEditKey+":") {
		t.Fatalf("env = %s", v)
	}
}

func TestBuiltinChildEnv(t *testing.T) {
	t.Setenv("ALMA_NODE_TURN_TOOLS_BUILTIN", "")
	env := BuiltinChildEnv([]string{"X=1", BuiltinEnv + "=stale"})
	if len(env) != 2 || env[0] != "X=1" || !strings.HasPrefix(env[1], BuiltinEnv+"=Bash:") {
		t.Fatalf("env = %v", env)
	}
	t.Setenv("ALMA_NODE_TURN_TOOLS_BUILTIN", "1")
	if env := BuiltinChildEnv([]string{BuiltinEnv + "=stale"}); len(env) != 0 {
		t.Fatalf("kill switch env = %v", env)
	}
}

func TestLoadRejects(t *testing.T) {
	for _, b := range []string{`{`, `{"tools":[]}`, `{"tools":[{"name":"A","inputSchema":{}},{"name":"A","inputSchema":{}}],"hashlineEdit":{"name":"Edit","inputSchema":{}}}`} {
		if _, err := load([]byte(b)); err == nil {
			t.Fatalf("load(%s) = nil error", b)
		}
	}
}
