package toolanalysis

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/toolgen"
)

func skillRun(t *testing.T, b *Bridge, body string) []string {
	t.Helper()
	w := httptest.NewRecorder()
	b.ServeSkills(w, httptest.NewRequest(http.MethodPost, SkillBridgePath, strings.NewReader(body)))
	if w.Code != 200 {
		t.Fatalf("status %d", w.Code)
	}
	return strings.Split(strings.TrimSuffix(w.Body.String(), "\n"), "\n")
}

const skillBody = `{"message":"make slides","skills":[{"id":"doc:pptx","name":"PPTX","description":"Slides"},{"id":"commit","name":"Commit Helper","description":"Git"}],%CTX%"model":"p1:m1"}`

func TestSkillBridge(t *testing.T) {
	answer := ""
	var gotSystem, gotPrompt string
	b := &Bridge{Generate: func(ctx context.Context, pid, mid, system, prompt string) (*Response, bool, error) {
		if pid != "p1" || mid != "m1" {
			t.Fatalf("model %s:%s", pid, mid)
		}
		gotSystem, gotPrompt = system, prompt
		Ready(ctx)
		return &Response{Text: answer}, true, nil
	}}
	body := strings.Replace(skillBody, "%CTX%", `"context":[{"role":"user","text":"before"}],`, 1)
	// Exact id, suffix, name (case-folded), an unknown id; duplicates stay.
	answer = "Sure: {\"skillIds\":[\"doc:pptx\",\"PPTX\",\"commit helper\",\"nope\",\"Pptx\"],\"reasoning\":\"r\"} ok}"
	l := skillRun(t, b, body)
	want := []string{
		`{"type":"progress","stage":"analyzing","message":"Analyzing your request for relevant skills..."}`,
		`{"type":"progress","stage":"selecting","message":"Selecting skills..."}`,
		`{"type":"progress","stage":"ready","message":"Selected 4 skills","selectedSkills":["doc:pptx","doc:pptx","commit","doc:pptx"]}`,
		`{"type":"result","result":{"skillIds":["doc:pptx","doc:pptx","commit","doc:pptx"],"reasoning":"r"}}`,
	}
	// The greedy span runs to the last '}': "… ok}" does not parse.
	if l[len(l)-1] != `{"type":"result","result":{"skillIds":[],"reasoning":"Failed to parse response"}}` || len(l) != 3 {
		t.Fatalf("greedy:\n%s", strings.Join(l, "\n"))
	}
	answer = "{\"skillIds\":[\"doc:pptx\",\"PPTX\",\"commit helper\",\"nope\",\"Pptx\"],\"reasoning\":\"r\"}"
	if l = skillRun(t, b, body); strings.Join(l, "\n") != strings.Join(want, "\n") {
		t.Fatalf("events:\n%s", strings.Join(l, "\n"))
	}
	if !strings.Contains(gotSystem, "- PPTX (id: doc:pptx): Slides\n- Commit Helper (id: commit): Git\n") ||
		gotPrompt != "Previous conversation context:\nuser: before\n\nCurrent user message: \"make slides\"\n\nAnalyze the current user message (considering the conversation context) and return the appropriate skills as JSON." {
		t.Fatalf("prompt:\n%s\n---\n%s", gotSystem, gotPrompt)
	}
	body = strings.Replace(skillBody, "%CTX%", "", 1)
	cases := []struct{ answer, last string }{
		{`{"skillIds":[]}`, `{"type":"result","result":{"skillIds":[]}}`},
		{`{"skillIds":["commit"],"reasoning":null}`, `{"type":"result","result":{"skillIds":["commit"],"reasoning":null}}`},
		{`42`, `{"type":"result","result":{"skillIds":[]}}`},
		{`{"skillIds":[1]}`, `{"type":"result","result":{"skillIds":[],"reasoning":"Analysis failed"}}`},
		{`{"skillIds":{"a":1}}`, `{"type":"result","result":{"skillIds":[],"reasoning":"Analysis failed"}}`},
		{`null`, `{"type":"result","result":{"skillIds":[],"reasoning":"Analysis failed"}}`},
	}
	for _, c := range cases {
		answer = c.answer
		l = skillRun(t, b, body)
		if l[len(l)-1] != c.last {
			t.Fatalf("%s:\n%s", c.answer, strings.Join(l, "\n"))
		}
		if strings.Contains(c.last, "Analysis failed") && l[len(l)-2] != `{"type":"progress","stage":"ready","message":"Skill analysis failed","selectedSkills":[]}` {
			t.Fatalf("%s: %v", c.answer, l)
		}
	}
	if gotPrompt != "User message: \"make slides\"\n\nAnalyze this message and return the appropriate skills as JSON." {
		t.Fatalf("prompt %q", gotPrompt)
	}

	// A failed request: Node's failure, after analyzing.
	b.Generate = func(ctx context.Context, _, _, _, _ string) (*Response, bool, error) {
		Ready(ctx)
		return nil, false, errors.New("boom")
	}
	if l = skillRun(t, b, body); len(l) != 3 || l[2] != `{"type":"result","result":{"skillIds":[],"reasoning":"Analysis failed"}}` {
		t.Fatalf("boom: %v", l)
	}
	// A provider Go does not build, or a skill with no description: Node's.
	b.Generate = func(context.Context, string, string, string, string) (*Response, bool, error) {
		return nil, false, toolgen.ErrNode
	}
	if l = skillRun(t, b, body); len(l) != 1 || !strings.HasPrefix(l[0], `{"type":"fallback"`) {
		t.Fatalf("defer: %v", l)
	}
	if l = skillRun(t, b, `{"message":"x","skills":[{"id":"a","name":"A"}],"model":"p1:m1"}`); len(l) != 1 || !strings.HasPrefix(l[0], `{"type":"fallback"`) {
		t.Fatalf("undefined: %v", l)
	}
	if l = skillRun(t, b, `{"message":"x","skills":[{"id":"a","name":"Σ","description":""}],"model":"p1:m1"}`); len(l) != 1 || !strings.HasPrefix(l[0], `{"type":"fallback"`) {
		t.Fatalf("sigma: %v", l)
	}
	// An unavailable provider, or no model: Node's empty results, no stages.
	b.Generate = func(context.Context, string, string, string, string) (*Response, bool, error) { return nil, false, nil }
	if l = skillRun(t, b, body); len(l) != 1 || l[0] != `{"type":"result","result":{"skillIds":[],"reasoning":"Tool model provider not available"}}` {
		t.Fatalf("unavailable: %v", l)
	}
	if l = skillRun(t, b, `{"message":"x","skills":[{"id":"a","name":"A","description":""}],"model":"bad"}`); len(l) != 1 || l[0] != `{"type":"result","result":{"skillIds":[],"reasoning":"Invalid tool model format"}}` {
		t.Fatalf("invalid: %v", l)
	}
}

func TestSkillLower(t *testing.T) {
	if jsLowerFull("İX") != "i\u0307x" {
		t.Fatal(jsLowerFull("İX"))
	}
}

func TestSkillChildEnv(t *testing.T) {
	t.Setenv("ALMA_NODE_SKILL_ANALYSIS", "")
	if got := SkillChildEnv([]string{"A=1", SkillEnv + "=old"}, "u"); strings.Join(got, " ") != "A=1 "+SkillEnv+"=u" {
		t.Fatalf("%v", got)
	}
	t.Setenv("ALMA_NODE_SKILL_ANALYSIS", "1")
	if got := SkillChildEnv([]string{SkillEnv + "=old"}, "u"); len(got) != 0 {
		t.Fatalf("%v", got)
	}
}
