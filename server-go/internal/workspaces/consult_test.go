package workspaces

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func mustParse(t *testing.T, s string) any {
	t.Helper()
	v, err := jsonx.Parse([]byte(s))
	if err != nil {
		t.Fatalf("%s: %v", s, err)
	}
	return v
}

func TestB72ReadTranscript(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "t.json")
	read := func(raw string) string {
		t.Helper()
		if err := os.WriteFile(f, []byte(raw), 0o644); err != nil {
			t.Fatal(err)
		}
		tr, ok := readTranscript(f)
		if !ok {
			return "DEFER"
		}
		return jsonx.MarshalString(tr.value())
	}
	empty := `{"version":1,"messages":[]}`
	for _, c := range []struct{ raw, want string }{
		{`not json`, empty},
		{`null`, empty},
		{`{"messages":{}}`, empty},
		{`{"messages":[null,1,{"role":"user"},{"role":"x","content":"c"},{"role":"user","content":"q","extra":1},{"role":"assistant","content":""}],"summary":{"text":5}}`,
			`{"version":1,"messages":[{"role":"user","content":"q","extra":1},{"role":"assistant","content":""}]}`},
		{`{"version":9,"messages":[],"summary":{"text":"s","count":"x"}}`, `{"version":1,"messages":[],"summary":{"text":"s","count":"x"}}`},
		{`{"messages":[{"role":"user","content":"\ud800"}]}`, "DEFER"},
		{"\xef\xbb\xbf{}", "DEFER"},
		{"{\"messages\":[\"\xff\"]}", "DEFER"},
	} {
		if got := read(c.raw); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.raw, got, c.want)
		}
	}
	if tr, ok := readTranscript(filepath.Join(dir, "missing.json")); !ok || len(tr.messages) != 0 {
		t.Errorf("missing file: %v %v", tr, ok)
	}
	// Written as JSON.stringify(t, null, 2), then read back.
	tr := &transcript{}
	tr.messages = append(tr.messages, mustParse(t, `{"id":"a","role":"user","content":"hi","at":"t"}`).(*jsonx.Object))
	if err := writeTranscript(filepath.Join(dir, "sub", "x.json"), tr); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "sub", "x.json"))
	want := "{\n  \"version\": 1,\n  \"messages\": [\n    {\n      \"id\": \"a\",\n      \"role\": \"user\",\n      \"content\": \"hi\",\n      \"at\": \"t\"\n    }\n  ]\n}"
	if string(raw) != want {
		t.Errorf("written:\n%s", raw)
	}
}

func TestB72Retained(t *testing.T) {
	tr := func(s string) *transcript {
		p := mustParse(t, s).(*jsonx.Object)
		out := &transcript{}
		for _, m := range p.Val("messages").([]any) {
			out.messages = append(out.messages, m.(*jsonx.Object))
		}
		out.summary, _ = jsonx.AsObject(p.Val("summary"))
		return out
	}
	ids := func(ms []*jsonx.Object) string {
		var s []string
		for _, m := range ms {
			s = append(s, content(m))
		}
		return strings.Join(s, ",")
	}
	for _, c := range []struct{ raw, want string }{
		{`{"messages":[{"id":"a","content":"1"},{"id":"b","content":"2"}]}`, "1,2"},
		{`{"messages":[{"id":"a","content":"1"},{"id":"b","content":"2"}],"summary":{"text":"","throughId":"a"}}`, "2"},
		{`{"messages":[{"id":"a","content":"1"},{"id":"b","content":"2"}],"summary":{"text":"","throughId":"zz"}}`, "1,2"},
		// undefined === undefined: the first message without an id matches.
		{`{"messages":[{"content":"1"},{"id":"b","content":"2"}],"summary":{"text":""}}`, "2"},
		// undefined !== null.
		{`{"messages":[{"content":"1"},{"id":null,"content":"2"},{"content":"3"}],"summary":{"text":"","throughId":null}}`, "3"},
		{`{"messages":[{"id":1,"content":"1"},{"id":"1","content":"2"}],"summary":{"text":"","throughId":"1"}}`, ""},
		{`{"messages":[{"id":{},"content":"1"}],"summary":{"text":"","throughId":{}}}`, "1"},
	} {
		if got := ids(tr(c.raw).retained()); got != c.want {
			t.Errorf("%s: got %q want %q", c.raw, got, c.want)
		}
	}
}

func TestB72Digest(t *testing.T) {
	msg := func(role, c string) *jsonx.Object { return obj("role", role, "content", c) }
	tr := &transcript{messages: []*jsonx.Object{msg("user", "q1"), msg("assistant", "a1"), msg("user", "q2")}}
	if got, _ := tr.digest(); got != "User: q1\n\nConsultant: a1\n\nUser: q2" {
		t.Errorf("digest %q", got)
	}
	tr.messages = append(tr.messages, msg("user", strings.Repeat("x", 6000)))
	if got, _ := tr.digest(); got != "" {
		t.Errorf("newest over budget stops the walk: %q", got)
	}
	tr = &transcript{messages: []*jsonx.Object{msg("user", "q")}, summary: obj("text", strings.Repeat("s", 1499)+"😀")}
	if _, ok := tr.digest(); ok {
		t.Error("a split pair is Node's")
	}
	tr.summary = obj("text", "sum", "throughId", "zz")
	if got, _ := tr.digest(); got != "Earlier (summarized): sum\n\nUser: q" {
		t.Errorf("summary digest %q", got)
	}
}

func TestB72Fmt(t *testing.T) {
	for _, c := range []struct {
		v    string
		want string
	}{
		{`null`, "(empty)"}, {`""`, "(empty)"}, {`[]`, "(empty)"}, {`"x"`, "x"}, {`0`, "0"}, {`false`, "false"},
		{`["a",1,null,{"b":2}]`, `a, 1, null, {"b":2}`}, {`{"a":[1]}`, `{"a":[1]}`},
	} {
		if got := fmtValue(mustParse(t, c.v)); got != c.want {
			t.Errorf("%s: %q", c.v, got)
		}
	}
}

func TestB72ListOptions(t *testing.T) {
	for _, c := range []struct{ opts, want string }{
		{`null`, "m: (none available)"},
		{`[]`, "m: (none available)"},
		{`{}`, "m: (none available)"},
		{`5`, "m: (none available)"},
		{`{"length":1}`, "DEFER"},
		{`"ab"`, "DEFER"},
		{`[{"value":"a"},{"value":"b","label":"B"},{"value":"c","label":"c","hint":"h"},{"label":"L"},{"hint":"h"},{}]`,
			"m (6): a; B [b]; c — h; L [undefined]; undefined — h; "},
		{`[{"value":null}]`, "DEFER"},
		{`[{"value":1}]`, "DEFER"},
		{`["s"]`, "DEFER"},
		{`[{"value":"a"},{"value":"b"},{"value":"c"}]`, "m (3): a; b … and 1 more"},
	} {
		got, err := listOptions("m", mustParse(t, c.opts), 2+boolInt(!strings.Contains(c.want, "more"))*10)
		if err != nil {
			got = "DEFER"
		}
		if got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.opts, got, c.want)
		}
	}
	if _, err := listOptions("m", mustParse(t, `[{"value":"a","hint":"`+strings.Repeat("h", 79)+`😀"}]`), 80); err == nil {
		t.Error("a hint cut through a pair is Node's")
	}
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func TestB72DescribeAndDiff(t *testing.T) {
	cfg := mustParse(t, `{"preferredAgents":["a","b"],"defaultModel":"p:m","restricted":{"tools":["Bash"]},"completionTemplates":[{"name":"PR","condition":"tests"},{"name":"x"}]}`)
	lines, err := describeConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"preferredAgents: a, b", "preferredSkills: (empty)", "defaultModel: p:m", "defaultReasoningEffort: (empty)", "restricted.tools: Bash",
		"restricted.mcpServers: (empty)", "restricted.models: (empty)", "restricted.agents: (empty)", "restricted.skills: (empty)", "completionTemplates: PR — tests, x — undefined"}
	if strings.Join(lines, "|") != strings.Join(want, "|") {
		t.Errorf("config:\n%s", strings.Join(lines, "\n"))
	}
	empty, _ := describeConfig(nil)
	if got := diffLines(empty, lines); strings.Join(got, ",") != "preferredAgents,defaultModel,restricted.tools,completionTemplates" {
		t.Errorf("diff %v", got)
	}
	for _, bad := range []string{`{"completionTemplates":"x"}`, `{"completionTemplates":false}`, `{"completionTemplates":[null]}`, `{"completionTemplates":[{"name":1}]}`} {
		if _, err := describeConfig(mustParse(t, bad)); err == nil {
			t.Errorf("%s: want a defer", bad)
		}
	}
	card, err := describeCard(mustParse(t, `{"brief":"b","resume":[{"uri":"alma://thread/1","label":"T"},{"uri":"u"}]}`))
	if err != nil || strings.Join(card, "|") != "brief: b|focus: (empty)|resume: T <alma://thread/1>, undefined <u>" {
		t.Errorf("card %v %v", card, err)
	}
	if c, _ := describeCard("str"); strings.Join(c, "|") != "brief: (empty)|focus: (empty)|resume: (empty)" {
		t.Errorf("string card %v", c)
	}
}

func TestB72CollectReferenced(t *testing.T) {
	saved := mustParse(t, `{"brief":"","focus":"","resume":[{"uri":"alma://thread/s","label":"S"},{"uri":"alma://thread/d","label":"dup"}]}`).(*jsonx.Object)
	draft := mustParse(t, `{"card":{"resume":[{"uri":"alma://thread/d"},{"uri":""},{"label":"no uri"}],"brief":"see @[Brief](alma://thread/b)"}}`)
	got, err := collectReferenced(saved, draft, "and @[Q](alma://thread/q)")
	if err != nil {
		t.Fatal(err)
	}
	if s := jsonx.MarshalString(got); s != `[{"uri":"alma://thread/d","label":"alma://thread/d"},{"uri":"alma://thread/b","label":"Brief"},{"uri":"alma://thread/s","label":"S"},{"uri":"alma://thread/q","label":"Q"}]` {
		t.Errorf("refs %s", s)
	}
	var many []string
	for i := 0; i < 12; i++ {
		many = append(many, "@[x](alma://thread/"+string(rune('a'+i))+")")
	}
	if got, _ := collectReferenced(nil, jsonx.NewObject(), strings.Join(many, " ")); len(got) != 10 {
		t.Errorf("cap: %d", len(got))
	}
	for _, bad := range []string{`{"card":{"resume":"x"}}`, `{"card":{"resume":[null]}}`, `{"card":{"resume":[{"uri":5}]}}`, `{"card":{"brief":5}}`} {
		if _, err := collectReferenced(nil, mustParse(t, bad), "q"); err == nil {
			t.Errorf("%s: want a defer", bad)
		}
	}
}

func TestB72Basename(t *testing.T) {
	for in, want := range map[string]string{"/a/b": "b", "/a/b/": "b", "/": "", "": "", "b": "b"} {
		if got := jsBasename(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func TestB72ConsultID(t *testing.T) {
	a, b := newConsultID(), newConsultID()
	if a == b || len(a) < 12 || strings.Trim(a, "0123456789abcdefghijklmnopqrstuvwxyz") != "" {
		t.Errorf("ids %q %q", a, b)
	}
}
