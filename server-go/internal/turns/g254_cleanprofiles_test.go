package turns

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

// g254Inputs builds clean_profiles_fixture.gen.ts's results, as JSON.
func g254Inputs() []string {
	q := jsjson.MarshalString
	rep := strings.Repeat
	lines := func(n, w int, tag string) string {
		out := make([]string, n)
		for i := range out {
			out[i] = tag + " " + strconv.Itoa(i) + " " + rep("x", w)
		}
		return strings.Join(out, "\n")
	}
	rows := make([]string, 200)
	for i := range rows {
		rows[i] = `{"i":` + strconv.Itoa(i) + `,"name":` + q(rep("n", 40)) + `}`
	}
	items := make([]string, 50)
	for i := range items {
		items[i] = `{"text":` + q(rep("t", 500+i)) + `}`
	}
	return []string{
		`{"title":"Short page","url":"https://example.invalid/a","markdown":` + q("# Hello\n\nshort body") + `}`,
		`{"title":"Long page","url":"https://example.invalid/b","markdown":` + q(lines(2000, 20, "line")) + `,"summary":` + q(rep("s", 600)) + `}`,
		`{"title":"Wide page","url":"https://example.invalid/c","markdown":` + q(rep("w", 30000)) + `}`,
		`{"elements":` + q(lines(1800, 30, "[button]")) + `,"url":"https://example.invalid/d"}`,
		`{"elements":` + q(rep("e", 26000)) + `}`,
		`{"result":` + q(rep("r", 9000)) + `,"logs":` + q(lines(300, 10, "log")) + `}`,
		`{"result":{"rows":[` + strings.Join(rows, ",") + `]}}`,
		`{"content":` + q(lines(1200, 40, "src")) + `,"totalLines":1200}`,
		`{"items":[` + strings.Join(items, ",") + `]}`,
	}
}

func g254Sha(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// TestCleanProfilesMatchNode (G254): the page reads, the DOM reads, the evals,
// a Read an override made compact and a compact plugin tool are cleaned in Go,
// byte for byte as cleanToolResult does (testdata/clean_profiles_fixture.json);
// the kill switch hands the ones on the default profile back to Node.
func TestCleanProfilesMatchNode(t *testing.T) {
	raw, err := os.ReadFile("testdata/clean_profiles_fixture.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx struct {
		Inputs []string `json:"inputs"`
		Cases  []struct {
			Tool   string `json:"tool"`
			Input  int    `json:"input"`
			Length int    `json:"length"`
			Sha    string `json:"sha"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatal(err)
	}
	inputs := g254Inputs()
	if len(inputs) != len(fx.Inputs) || len(fx.Cases) != 8*len(inputs) {
		t.Fatalf("%d inputs, fixture %d inputs %d cases", len(inputs), len(fx.Inputs), len(fx.Cases))
	}
	for i, in := range inputs {
		if g254Sha(in) != fx.Inputs[i] {
			t.Fatalf("input %d differs from the generator's", i)
		}
	}
	for _, k := range fx.Cases {
		c := &resultCleaner{tool: k.Tool}
		got := jsjson.MarshalString(c.clean(decodeJS(t, inputs[k.Input]), "compact"))
		if c.fallback {
			t.Errorf("%s/%d: fell back to Node", k.Tool, k.Input)
			continue
		}
		if n := utf16Len(got); n != k.Length || g254Sha(got) != k.Sha {
			t.Errorf("%s/%d: %d chars, Node %d: %.300s", k.Tool, k.Input, n, k.Length, got)
		}
	}
	t.Setenv("ALMA_NODE_CLEAN_DEFAULT_PROFILE", "1")
	for tool, fb := range map[string]bool{"BrowserEval": true, "Read": true, "plugin_lookup": true, "BrowserRead": false, "ChromeRelayReadDom": false} {
		c := &resultCleaner{tool: tool}
		c.clean(decodeJS(t, inputs[4]), "compact")
		if c.fallback != fb {
			t.Errorf("kill switch: %s fallback %v", tool, c.fallback)
		}
	}
}
