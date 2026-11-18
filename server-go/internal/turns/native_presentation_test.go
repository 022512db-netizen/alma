package turns

import (
	"encoding/json"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

// TestPresentationCatalog replays presentation_catalog.json's cases, which
// electron/tools/presentationCatalog.go.test.ts records from the real tools.
func TestPresentationCatalog(t *testing.T) {
	var fx struct {
		Cases []struct {
			Tool   string          `json:"tool"`
			Input  json.RawMessage `json:"input"`
			Output json.RawMessage `json:"output"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(presentationCatalogJSON, &fx); err != nil {
		t.Fatal(err)
	}
	if len(fx.Cases) == 0 || len(presentationCatalog().icons) < 1000 || len(presentationCatalog().designs) == 0 || len(presentationCatalog().layouts) == 0 {
		t.Fatal("empty catalog")
	}
	for i, c := range fx.Cases {
		v, _ := jsjson.Decode(c.Input)
		in, ok := nativeValidate(c.Tool, v)
		if !ok {
			t.Errorf("#%d %s %s: Go's schema rejects it", i, c.Tool, c.Input)
			continue
		}
		out, ok := presentationRun(c.Tool, in)
		if !ok {
			t.Errorf("#%d %s %s: Go hands it to Node", i, c.Tool, c.Input)
			continue
		}
		want, _ := jsjson.Normalize(c.Output)
		if got := jsjson.MarshalString(out); got != string(want) {
			t.Errorf("#%d %s %s:\n got %.600s\nwant %.600s", i, c.Tool, c.Input, got, want)
		}
	}
}

func TestPresentationHandsBack(t *testing.T) {
	for _, q := range []string{"İstanbul", "\u212aelvin"} {
		for _, tool := range []string{"PresentationListDesigns", "PresentationListLayouts", "PresentationListIcons"} {
			in, _ := nativeValidate(tool, jsjson.Obj("query", q))
			if _, ok := presentationRun(tool, in); ok {
				t.Errorf("%s %q: JS lowercases it into ASCII; Go answers", tool, q)
			}
		}
	}
}

func TestPresToFixed3(t *testing.T) {
	for _, c := range []struct{ in, want float64 }{
		{0.0625, 0.063}, // a tie: toFixed rounds up, strconv to even
		{0.1875, 0.188},
		{1.0005, 1}, // 1.0005 is just below the tie as a double
		{0, 0},
		{13.333 * (10 / 13.333), 10},
		{0.85 * (10 / 13.333), 0.638},
	} {
		if got := presToFixed3(c.in); got != c.want {
			t.Errorf("presToFixed3(%v) = %v, want %v", c.in, got, c.want)
		}
	}
}
