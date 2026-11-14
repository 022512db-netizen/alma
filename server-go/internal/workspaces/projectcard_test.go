package workspaces

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestB48ParseCard(t *testing.T) {
	m := func(v any) string { return string(jsonx.Marshal(dropUndef(v))) }
	for _, c := range []struct{ raw, want string }{
		{``, `null`},
		{`null`, `null`},
		{`not json`, `null`},
		{`5`, `{"brief":"","focus":"","resume":[]}`},
		{`[]`, `{"brief":"","focus":"","resume":[]}`},
		{`{"brief":" b ","focus":1,"resume":[{"uri":" alma://thread/x ","label":" X ","note":" "},{"uri":"nope"},null,"s"],"updatedAt":"u","proposal":[]}`,
			`{"brief":"b","focus":"","resume":[{"uri":"alma://thread/x","label":"X"}],"updatedAt":"u","proposal":{"reason":"","proposedAt":"NOW"}}`},
		{`{"proposal":{"focus":"f","resume":"x","reason":" r ","proposedAt":"p","source":"cli"}}`,
			`{"brief":"","focus":"","resume":[],"proposal":{"focus":"f","reason":"r","proposedAt":"p","source":"cli"}}`},
		{`{"proposal":{"resume":[]}}`, `{"brief":"","focus":"","resume":[],"proposal":{"resume":[],"reason":"","proposedAt":"NOW"}}`},
	} {
		card, err := parseCard(c.raw, "NOW")
		if err != nil {
			t.Fatalf("%s: %v", c.raw, err)
		}
		var got string
		if card == nil {
			got = "null"
		} else {
			got = m(card)
		}
		if got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.raw, got, c.want)
		}
	}
	for _, raw := range []any{`{"brief":"\ud800"}`, int64(5), []byte("x")} {
		if _, err := parseCard(raw, "NOW"); err != errDefer {
			t.Errorf("%v: %v, want a defer", raw, err)
		}
	}
	if card, _ := parseCard(nil, "NOW"); card != nil {
		t.Errorf("NULL column: %v", card)
	}
	// A cut through a surrogate pair is Node's.
	if _, err := parseCard(`{"brief":"`+strings.Repeat("a", 1999)+`😀"}`, "NOW"); err != errDefer {
		t.Errorf("split pair: %v", err)
	}
	if card, err := parseCard(`{"brief":"`+strings.Repeat("a", 1998)+`😀x"}`, "NOW"); err != nil || card.Val("brief") != strings.Repeat("a", 1998)+"😀" {
		t.Errorf("whole pair: %v", err)
	}
}

func TestB48Named(t *testing.T) {
	ptr := func(uri, label string) []any {
		o := jsonx.NewObject()
		o.Set("uri", uri)
		o.Set("label", label)
		return []any{o}
	}
	for _, c := range []struct {
		uri, label string
		raw        bool
	}{
		{"alma://thread/x", "Title", false},
		{"alma://thread/x", "alma://thread/x", true},
		{"alma://thread/x", "alma://other", true},
		{"alma://thread/x", "@thread/x", true},
		{"alma://thread/x", "@thread/y", false},
		{"alma://thread/x", "  ", true},
	} {
		if _, err := named(ptr(c.uri, c.label)); (err != nil) != c.raw {
			t.Errorf("%q: %v", c.label, err)
		}
	}
}

func TestB48ParseConfig(t *testing.T) {
	p, _ := jsonx.Parse([]byte(`{"preferredAgents":[" a ","",3],"preferredSkills":"s","defaultModel":" m ","defaultReasoningEffort":"` + strings.Repeat("e", 25) + `","restricted":null,"completionTemplates":[{"name":" n ","condition":" c "},{"name":"","condition":"c"},"x",null],"updatedAt":"u"}`))
	cfg, err := parseConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"preferredAgents":["a"],"defaultModel":"m","defaultReasoningEffort":"` + strings.Repeat("e", 20) + `","restricted":{},"completionTemplates":[{"name":"n","condition":"c"}],"updatedAt":"u"}`
	if got := string(jsonx.Marshal(dropUndef(cfg))); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if cfg, _ := parseConfig(nil); cfg != nil {
		t.Errorf("null: %v", cfg)
	}
	var list []any
	for i := 0; i < 40; i++ {
		list = append(list, "x")
	}
	if got := cleanStringList(list).([]any); len(got) != 32 {
		t.Errorf("cap: %d", len(got))
	}
}
