package turnprep

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func parse(t *testing.T, s string) *jsonx.Object {
	t.Helper()
	v, err := jsonx.Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	o, _ := jsonx.AsObject(v)
	return o
}

const base = `"prompt":{"result":{"systemPrompt":"BASE","dynamicContext":"DYN","fileMemoryContext":"F"}}`

func TestComposeHead(t *testing.T) {
	guide := parse(t, `{"result":{"prompt":"+GUIDE","clues":"+CLUES"}}`)
	for _, tc := range []struct {
		name, prompt, sys, dyn, why string
	}{
		{"all", `{` + base + `,"skills":{"result":{"skillIds":["a"],"prompt":"+SK"}},"channel":{"result":{"system":"+CH","dynamic":"+CD"}},"project":{"result":"PROJ"},"refs":{"result":"REFS"}}`,
			"BASE+GUIDE+SK+CH\n\nPROJ\n\nREFS", "DYN+CD+CLUES", ""},
		{"no skills picked, empty card and refs, no channel", `{` + base + `,"skills":{"result":{"skillIds":[],"prompt":"+SK"}},"project":{"result":""},"refs":{"result":""}}`,
			"BASE+GUIDE", "DYN+CLUES", ""},
		{"skills fell back", `{` + base + `,"skills":{"fallback":"x"},"project":{"result":""},"refs":{"result":""}}`, "", "", "skills"},
		{"refs not asked", `{` + base + `,"skills":{"result":{"skillIds":[],"prompt":""}},"project":{"result":""}}`, "", "", "refs"},
		{"channel fell back", `{` + base + `,"skills":{"result":{"skillIds":[],"prompt":""}},"channel":{"fallback":"x"},"project":{"result":""},"refs":{"result":""}}`, "", "", "channel"},
		{"no base", `{"skills":{"result":{"skillIds":[],"prompt":""}}}`, "", "", "prompt"},
	} {
		h, why := ComposeHead(parse(t, tc.prompt), guide)
		if why != tc.why {
			t.Errorf("%s: why %q, want %q", tc.name, why, tc.why)
			continue
		}
		if why != "" {
			if h != nil {
				t.Errorf("%s: head with a fallback", tc.name)
			}
			continue
		}
		if h.SystemPrompt != tc.sys || h.DynamicContext != tc.dyn {
			t.Errorf("%s: got %q / %q", tc.name, h.SystemPrompt, h.DynamicContext)
		}
	}
	if _, why := ComposeHead(parse(t, `{`+base+`}`), parse(t, `{"fallback":"x","toolSearch":true}`)); why != "guide" {
		t.Errorf("guide fallback: why %q", why)
	}
	if _, why := ComposeHead(parse(t, `{`+base+`}`), nil); why != "guide" {
		t.Errorf("no guide: why %q", why)
	}
}

// The bytes Node's compareGoHead reads.
func TestHeadAnswerBytes(t *testing.T) {
	h := &Head{SystemPrompt: "a\n\"b\"", DynamicContext: ""}
	if got := string(jsonx.Marshal(h.Answer(""))); got != `{"result":{"systemPrompt":"a\n\"b\"","dynamicContext":""}}` {
		t.Errorf("result: %s", got)
	}
	if got := string(jsonx.Marshal((*Head)(nil).Answer("skills"))); got != `{"fallback":"skills"}` {
		t.Errorf("fallback: %s", got)
	}
}

func TestHeadsTakeOnce(t *testing.T) {
	var h Heads
	if h.Take("x") != nil {
		t.Fatal("empty store")
	}
	o := jsonx.NewObject()
	h.Put("x", o)
	if h.Take("x") != o || h.Take("x") != nil {
		t.Fatal("take once")
	}
}

func TestEnabledKillSwitches(t *testing.T) {
	for _, k := range []string{"ALMA_NODE_GEN_PREPARE", "ALMA_NODE_GEN_OWNER", "ALMA_NODE_GEN_REGISTRY"} {
		t.Setenv(k, "1")
		if Enabled() {
			t.Errorf("%s=1: enabled", k)
		}
		t.Setenv(k, "")
	}
	if !Enabled() {
		t.Error("not enabled")
	}
}
