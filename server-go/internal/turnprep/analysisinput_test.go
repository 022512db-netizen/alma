package turnprep

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestAnalysisInputTextMatchesNode replays testdata/analysis_input_fixture.json
// (Node's buildAnalysisInputText, from its .gen.ts): out null is Node's
// throw, or (lone) a cut that leaves half a surrogate pair; Go defers on both.
func TestAnalysisInputTextMatchesNode(t *testing.T) {
	b, err := os.ReadFile("testdata/analysis_input_fixture.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name    string          `json:"name"`
		Message json.RawMessage `json:"message"`
		Out     *string         `json:"out"`
		Lone    bool            `json:"lone"`
	}
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) < 30 {
		t.Fatalf("fixture has %d cases", len(cases))
	}
	for _, c := range cases {
		v, err := jsonx.Parse(c.Message)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		m, _ := jsonx.AsObject(v)
		got, ok := AnalysisInputText(m)
		switch {
		case c.Out == nil && ok:
			t.Errorf("%s: Go answered %q where Node threw or cut a pair (lone=%v)", c.Name, got, c.Lone)
		case c.Out != nil && !ok:
			t.Errorf("%s: Go deferred where Node answered %q", c.Name, *c.Out)
		case c.Out != nil && got != *c.Out:
			t.Errorf("%s:\n go   %q\n node %q", c.Name, got, *c.Out)
		}
	}
}

func TestExcerptTextSurrogateCut(t *testing.T) {
	// 207 units, the emoji at 5-6. Room 7: head ceil(5.25) = 6 cuts the
	// pair; room 9: head 7 keeps it whole.
	s := "abcde😀" + strings.Repeat("y", 200)
	if _, ok := excerptText("abc", 10); !ok {
		t.Fatal("short text deferred")
	}
	full := len16(excerptMarker(len16(s)))
	if got, ok := excerptText(s, full+7); ok {
		t.Fatalf("a cut inside the emoji answered %q", got)
	}
	if got, ok := excerptText(s, full+9); !ok || got[:len("abcde😀")] != "abcde😀" {
		t.Fatalf("an even cut: %q %v", got, ok)
	}
}
