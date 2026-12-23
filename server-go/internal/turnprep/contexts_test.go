package turnprep

import (
	"encoding/json"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

func TestContextsCheckBytes(t *testing.T) {
	mc, ok := MemoryContextAnswer(parseObj(t, `{"result":{"context":"m<1","usedMemories":[]}}`))
	if !ok || mc != "m<1" {
		t.Fatal(mc, ok)
	}
	if mc, ok := MemoryContextAnswer(parseObj(t, `{"timeout":true}`)); !ok || mc != "" {
		t.Fatal("timeout", mc, ok)
	}
	if _, ok := MemoryContextAnswer(parseObj(t, `{"fallback":"x"}`)); ok {
		t.Fatal("fallback read as Go's")
	}
	fm, ok := FileMemoryAnswer(parseObj(t, `{"prompt":{"result":{"systemPrompt":"s","dynamicContext":"d","fileMemoryContext":"\n\nFM"}}}`))
	if !ok || fm != "\n\nFM" {
		t.Fatal(fm, ok)
	}
	msgs := []any{
		parseObj(t, `{"id":"u1","role":"user","parts":[]}`),
		parseObj(t, `{"id":"a1","role":"assistant","parts":[]}`),
		parseObj(t, `{"id":"u2","role":"user"}`),
		parseObj(t, `{"id":"u3","role":"user","parts":[{"type":"text","text":"x"}]}`),
	}
	q := &Request{Head: &Head{DynamicContext: "dyn", Once: []string{"<a>1</a>"}}, FileMemory: fm, FileMemoryOK: true, MemoryContext: mc, MemoryContextOK: true,
		Tail: &nodebridge.TurnSystemTail{}, Messages: msgs}
	p := &nodebridge.TurnPrepareResponse{GoPrepare: &nodebridge.TurnGoPrepare{}, TurnContexts: &nodebridge.TurnContextsWire{
		UserIDs: []string{"u1", "u3"}, Memory: "m<1", Dynamic: "dyn", FileMemory: "\n\nFM", Once: []string{"<a>1</a>"}}}
	o := checkContexts(q, p)
	if !o.Agrees {
		t.Fatalf("%+v", o)
	}
	if got, want := string(jsonx.Marshal(contextsObject(p.TurnContexts))), `{"userIds":["u1","u3"],"memory":"m<1","dynamic":"dyn","fileMemory":"\n\nFM","once":["<a>1</a>"]}`; got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	p.TurnContexts = &nodebridge.TurnContextsWire{UserIDs: []string{"u1"}, Memory: "m<1", Dynamic: "dyn", FileMemory: "\n\nFM", Once: []string{"<a>1</a>"}}
	if o := checkContexts(q, p); o.Agrees || o.Diff == "" {
		t.Fatalf("a missing user id agreed: %+v", o)
	}
	q.Tail.Activity = true
	if o := checkContexts(q, p); o.Why != "the activity context is Node's" {
		t.Fatalf("activity on, part not read: %+v", o)
	}
	// G212: the activity part Go built goes after the dynamic context.
	q.ActivityRead, q.ActivityWhy = true, "relevance: bridge failed"
	if o := checkContexts(q, p); o.Why != "the activity context: relevance: bridge failed" {
		t.Fatalf("activity part Node's: %+v", o)
	}
	q.ActivityWhy, q.ActivityExtra = "", "\n\n## Recent activity context"
	p.TurnContexts = &nodebridge.TurnContextsWire{UserIDs: []string{"u1", "u3"}, Memory: "m<1", Dynamic: "dyn\n\n## Recent activity context", FileMemory: "\n\nFM", Once: []string{"<a>1</a>"}}
	if o := checkContexts(q, p); !o.Agrees || p.TurnContexts.Dynamic != "dyn\n\n## Recent activity context" {
		t.Fatalf("activity part: %+v", o)
	}
	p.TurnContexts = &nodebridge.TurnContextsWire{UserIDs: []string{"u1", "u3"}, Memory: "m<1", Dynamic: "dyn", FileMemory: "\n\nFM", Once: []string{"<a>1</a>"}}
	if o := checkContexts(q, p); o.Agrees || o.Diff == "" {
		t.Fatalf("Node without the part agreed: %+v", o)
	}
	p.TurnContexts.Dynamic, p.TurnContexts.Once = "dyn\n\n## Recent activity context", nil
	if o := checkContexts(q, p); o.Agrees || o.Diff == "" {
		t.Fatalf("Node without the once block agreed: %+v", o)
	}
}

func TestAttemptCheckBytes(t *testing.T) {
	q := &Request{Attempt: AttemptRequest("gemini-2.5-pro", "google", false)}
	p := &nodebridge.TurnPrepareResponse{AttemptCompletionInGo: json.RawMessage(`{"modelId":"gemini-2.5-pro","providerType":"google","imageOutput":false}`)}
	if o := checkAttempt(q, p); !o.Agrees {
		t.Fatalf("%+v", o)
	}
	p.AttemptCompletionInGo = json.RawMessage(`{"modelId":"gemini-2.5-pro","providerType":"google","imageOutput":true}`)
	if o := checkAttempt(q, p); o.Agrees {
		t.Fatal("imageOutput differs but agreed")
	}
}
