package server

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func g7Obj(t *testing.T, s string) *jsonx.Object {
	t.Helper()
	v, err := jsonx.Parse([]byte(s))
	o, ok := jsonx.AsObject(v)
	if err != nil || !ok {
		t.Fatalf("parse %s: %v", s, err)
	}
	return o
}

const g7Prompt = `{"prompt":{"result":{"systemPrompt":"B","dynamicContext":"D","fileMemoryContext":""}},"skills":{"result":{"skillIds":["s"],"prompt":"+S"}},"project":{"result":"P"},"refs":{"result":""}}`

// G7a: the head rides in the answer Node already waits for, as these bytes.
func TestTurnPrepHeadFrames(t *testing.T) {
	s := &Server{}
	// The guide in turn_prompt: composed at once.
	out := g7Obj(t, `{"prompt":{"result":{"systemPrompt":"B","dynamicContext":"D","fileMemoryContext":""}},"skills":{"result":{"skillIds":[],"prompt":""}},"guide":{"result":{"prompt":"+G"}},"project":{"result":""},"refs":{"result":"R"}}`)
	s.turnPromptHead("t1", g7Obj(t, `{"prepareId":"gp1","guide":{}}`), out)
	if got := string(jsonx.Marshal(out.Val("head"))); got != `{"result":{"systemPrompt":"B+G\n\nR","dynamicContext":"D"}}` {
		t.Errorf("turn_prompt head: %s", got)
	}
	// The guide in turn_tools: the prompt answer waits, unchanged.
	out = g7Obj(t, g7Prompt)
	s.turnPromptHead("t1", g7Obj(t, `{"prepareId":"gp2"}`), out)
	if out.Has("head") {
		t.Errorf("turn_prompt answered a head without its guide: %s", jsonx.Marshal(out))
	}
	tools := g7Obj(t, `{"catalog":{"result":{}},"guide":{"result":{"prompt":"+G"},"toolSearch":true}}`)
	s.turnToolsHead(g7Obj(t, `{"threadId":"t1","prepareId":"gp2"}`), tools)
	if got := string(jsonx.Marshal(tools.Val("head"))); got != `{"result":{"systemPrompt":"B+G+S\n\nP","dynamicContext":"D"}}` {
		t.Errorf("turn_tools head: %s", got)
	}
	// Taken once.
	tools = g7Obj(t, `{"guide":{"result":{"prompt":"+G"}}}`)
	s.turnToolsHead(g7Obj(t, `{"threadId":"t1","prepareId":"gp2"}`), tools)
	if got := string(jsonx.Marshal(tools.Val("head"))); got != `{"fallback":"no turn_prompt"}` {
		t.Errorf("second turn_tools: %s", got)
	}
	// No prepareId (an older Node), or the kill switch: no head.
	tools = g7Obj(t, `{"guide":{"result":{"prompt":"+G"}}}`)
	s.turnToolsHead(g7Obj(t, `{"threadId":"t1"}`), tools)
	t.Setenv("ALMA_NODE_GEN_PREPARE", "1")
	out = g7Obj(t, g7Prompt)
	s.turnPromptHead("t1", g7Obj(t, `{"prepareId":"gp3","guide":{}}`), out)
	if tools.Has("head") || out.Has("head") {
		t.Error("a head with no prepareId or under the kill switch")
	}
}
