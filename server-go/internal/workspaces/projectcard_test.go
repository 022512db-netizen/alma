package workspaces

import (
	"context"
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
	for _, c := range []struct {
		uri, label string
		raw        bool
	}{
		{"alma://thread/x", "Title", false},
		{"alma://thread/x", "alma://thread/x", true},
		{"alma://thread/x", "alma://other", true},
		{"alma://thread/x", "@thread/x", true},
		{"alma://thread/x", " @thread/x ", true},
		{"alma://thread/x", "@thread/y", false},
		{"alma://thread/x", "  ", true},
	} {
		if got := rawLabel(c.uri, c.label); got != c.raw {
			t.Errorf("%q: %v", c.label, got)
		}
	}

	ptr := func(uri, label, note string) *jsonx.Object {
		o := jsonx.NewObject()
		o.Set("uri", uri)
		o.Set("label", label)
		if note != "" {
			o.Set("note", note)
		}
		return o
	}
	in := []any{
		ptr("alma://thread/a", "alma://thread/a", "n"),
		ptr("alma://thread/b", "Kept", ""),
		ptr("alma://thread/gone", "@thread/gone", ""),
		ptr("alma://snippet/s", "alma://snippet/s", ""),
		ptr("alma://message/m", "", ""),
		ptr("alma://thread/odd", "alma://thread/odd", ""),
	}
	var asked []string
	s := &Service{Resolve: func(_ context.Context, uri string, full bool) (*jsonx.Object, bool, error) {
		asked = append(asked, uri)
		if full {
			t.Errorf("full resolve of %s", uri)
		}
		c := jsonx.NewObject()
		switch uri {
		case "alma://thread/a":
			c.Set("exists", true)
			c.Set("title", "  "+strings.Repeat("标", 201)+" ")
		case "alma://thread/gone":
			c.Set("exists", false)
			c.Set("title", "gone")
		case "alma://snippet/s":
			c.Set("exists", true)
			c.Set("title", "  ")
		case "alma://message/m":
			c.Set("exists", true)
			c.Set("title", "Msg")
		case "alma://thread/odd":
			c.Set("exists", "yes")
			c.Set("title", "Odd")
		}
		return c, true, nil
	}}
	out, err := s.named(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"uri":"alma://thread/a","label":"` + strings.Repeat("标", 200) + `","note":"n"},{"uri":"alma://thread/b","label":"Kept"},{"uri":"alma://thread/gone","label":"@thread/gone"},{"uri":"alma://snippet/s","label":"alma://snippet/s"},{"uri":"alma://message/m","label":"Msg"},{"uri":"alma://thread/odd","label":"alma://thread/odd"}]`
	if got := string(jsonx.Marshal(out)); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if strings.Join(asked, ",") != "alma://thread/a,alma://thread/gone,alma://snippet/s,alma://message/m,alma://thread/odd" {
		t.Errorf("asked %v", asked)
	}
	if in[0].(*jsonx.Object).Val("label") != "alma://thread/a" {
		t.Error("the input pointer changed")
	}

	// No resolver, or one that cannot make the card: the request defers.
	if _, err := (&Service{}).named(context.Background(), in[:1]); err == nil {
		t.Error("nil Resolve named a raw pointer")
	}
	if out, err := (&Service{}).named(context.Background(), in[1:2]); err != nil || len(out) != 1 {
		t.Errorf("nil Resolve, named pointer: %v", err)
	}
	s.Resolve = func(context.Context, string, bool) (*jsonx.Object, bool, error) { return nil, false, errDefer }
	if _, err := s.named(context.Background(), in[:1]); err == nil {
		t.Error("a failed resolve did not defer")
	}
	// A cut through a surrogate pair defers (cleanText).
	s.Resolve = func(context.Context, string, bool) (*jsonx.Object, bool, error) {
		c := jsonx.NewObject()
		c.Set("exists", true)
		c.Set("title", strings.Repeat("a", 199)+"😀")
		return c, true, nil
	}
	if _, err := s.named(context.Background(), in[:1]); err == nil {
		t.Error("a split pair did not defer")
	}
}

func TestB48ParseConfig(t *testing.T) {
	p, _ := jsonx.Parse([]byte(`{"preferredAgents":[" a ","",3],"preferredSkills":"s","defaultModel":" m ","defaultReasoningEffort":"` + strings.Repeat("e", 25) + `","defaultFastMode":true,"restricted":null,"completionTemplates":[{"name":" n ","condition":" c "},{"name":"","condition":"c"},"x",null],"updatedAt":"u"}`))
	cfg, err := parseConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"preferredAgents":["a"],"defaultModel":"m","defaultReasoningEffort":"` + strings.Repeat("e", 20) + `","defaultFastMode":true,"restricted":{},"completionTemplates":[{"name":"n","condition":"c"}],"updatedAt":"u"}`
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
