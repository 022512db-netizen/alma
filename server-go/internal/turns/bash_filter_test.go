package turns

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// filterLines are the texts every pattern of TestBashFilterGo runs on.
var filterLines = []string{
	"", "error: build failed", "ERROR 42", "Warning: x", "ok", "a.b", "a\tb", "a\vb", "a\u00a0b", "a\u2028b",
	"[x] done", "{1,2}", "path\\to", "k", "K", "\u212a", "s", "\u017f", "ab12_", "-", "^$", "\u00e9", "\u00c9",
	"aaa", "abcabc", "x\ry", "\x00", "café", "e]", "}", "Q", "/q/", "\b",
}

// filterPatterns are Go's to run, matching what new RegExp(p, 'i') keeps.
var filterPatterns = []string{
	"error", "^ok$", "a.b", `a\sb`, `a\Sb`, `\d+`, `\D`, `\w+_`, `\W`, `\bk\b`, `\B`,
	"[a-c]+", "[^a-z]", "[]", "[^]", `[\d-]`, "[-a]", "[a-]", `[\s]`, `[\S]`, `[\w.]`, `[\b]`,
	"[Z-a]", "[[]", `[\]]`, `\[x\]`, "x]", "a{2}", "a{2,}", "(ab){2}", "(?:ab)+?", "a|^ok",
	`\x41`, `[\x61]`, `\0`, `\t`, `\v`, `\/q\/`, `\q`, `\Q`, `\e`, `[\B]`, `\-`, "K", "S", `^\$$`,
	"}", "{", "{,2}", "a{,2}", "e]", `\{1,2\}`, "x{1,2", "{1,2", "{a}", "^$", "", "x.y", "[^\\s\\S]",
}

// filterNode are what Node words or Go does not take on.
var filterNode = []string{
	"(?=a)", "(?!a)", "(?<=a)b", "(?<n>a)", `(a)\1`, `\k<n>`, `\u0041`, `\cA`, `\x80`, `\01`,
	"é", "*a", "a**", "^*", "a{2}{3}", "(", ")", "[a", `\`, "[z-a]", `[\d-z]`, `[a-\d]`, "a{1001}", "|+", "(?i)a", "{1,2}", "{3}",
}

func TestBashFilterGo(t *testing.T) {
	for _, p := range filterNode {
		if _, ok := bashFilterGo(p, "a"); ok {
			t.Errorf("%q: Go's", p)
		}
	}
	text := strings.Join(filterLines, "\n")
	got := map[string]string{}
	for _, p := range filterPatterns {
		out, ok := bashFilterGo(p, text, "")
		if !ok {
			t.Errorf("%q: left to Node", p)
			continue
		}
		got[p] = out[0]
		if out[1] != "" && !(p == "" || p == "^$") {
			t.Errorf("%q on an empty text: %q", p, out[1])
		}
	}
	for p, want := range map[string]string{
		"error": "error: build failed\nERROR 42",
		"^ok$":  "ok",
		"[]":    "",
		"K":     "ok\nk\nK",
	} {
		if got[p] != want {
			t.Errorf("%q: %q, want %q", p, got[p], want)
		}
	}

	// An astral character is two code units to JS: Node's where it counts.
	if _, ok := bashFilterGo("a.b", "a\U0001F600b"); ok {
		t.Error("astral with .")
	}
	if out, ok := bashFilterGo("ab", "ab\U0001F600"); !ok || out[0] != "ab\U0001F600" {
		t.Errorf("astral without a wide atom: %q %v", out, ok)
	}
	if _, ok := bashFilterGo("a", "a\xff"); ok {
		t.Error("invalid UTF-8")
	}
	t.Setenv("ALMA_NODE_BASH_FILTER", "1")
	if _, ok := bashFilterGo("a", "a"); ok {
		t.Error("kill switch")
	}
	t.Setenv("ALMA_NODE_BASH_FILTER", "")

	// Against V8 itself, where node is at hand.
	node, err := exec.LookPath("node")
	if err != nil {
		t.Log("no node: V8 comparison skipped")
		return
	}
	in, _ := json.Marshal(map[string]any{"patterns": filterPatterns, "node": filterNode, "text": text})
	script := `const d = JSON.parse(require('fs').readFileSync(0, 'utf8'));
const out = {};
for (const p of d.patterns) { try { const re = new RegExp(p, 'i'); out[p] = d.text.split('\n').filter(l => re.test(l)).join('\n'); } catch (e) { out[p] = 'SyntaxError: ' + e.message; } }
const bad = [];
for (const p of d.node) { try { new RegExp(p, 'i'); } catch { bad.push(p); } }
process.stdout.write(JSON.stringify({out, bad}));`
	cmd := exec.Command(node, "-e", script)
	cmd.Stdin = strings.NewReader(string(in))
	cmd.Env = append(os.Environ(), "NODE_OPTIONS=")
	b, err := cmd.Output()
	if err != nil {
		t.Fatalf("node: %v", err)
	}
	var res struct {
		Out map[string]string
		Bad []string
	}
	if err := json.Unmarshal(b, &res); err != nil {
		t.Fatal(err)
	}
	for _, p := range filterPatterns {
		if got[p] != res.Out[p] {
			t.Errorf("%q:\n go   %q\n node %q", p, got[p], res.Out[p])
		}
	}
	t.Logf("Node's SyntaxErrors among the Node-only patterns: %q", res.Bad)
}
