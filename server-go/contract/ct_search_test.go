//go:build contract

package contract

import (
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

var mcSearchResultShape = obj{
	"id": "string", "title": "string", "workspaceId": "string|null", "workspaceName": "string|null",
	"model": "string|null", "isGenerating": "bool", "createdAt": "string", "updatedAt": "string",
	"matchCount": "number", "messages": "array",
	"hits?": arr{obj{"messageId": "string", "role": "string", "snippet": "string"}},
}

func mcSearchFind(list []any, id string) map[string]any {
	for _, r := range list {
		if dig(r, "id") == id {
			return r.(map[string]any)
		}
	}
	return nil
}

// TestSearchThreads: message content indexed by a real turn, title-only
// matches, metadataOnly, hits, workspace scoping, limit and validation.
func TestSearchThreads(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	wsA := mcWorkspace(t, c, t.TempDir())
	wsB := mcWorkspace(t, c, t.TempDir())

	tok := mcToken("ctsrch")
	th := ctThread(t, c, map[string]any{"model": model, "workspaceId": wsA["id"]})
	tid := str(th["id"])
	llm.On(mockllm.MatchUserText(tok), mockllm.Reply{Text: "The answer mentions " + tok + " too."})
	ws := wsDial(t, "/ws/threads")
	turnEvents(t, ws, generate(t, ws, tid, model, "Tell me about "+tok+" please"), tid)

	// route: GET /api/search/threads
	for _, q := range []string{"", "%20%20"} {
		assertShape(t, "search without q", c.get("/api/search/threads?q="+q).Want(400).Obj(), obj{"error": `Query parameter "q" is required`})
	}

	var hit map[string]any
	eventually(t, 10*time.Second, "turn indexed for search", func() bool {
		hit = mcSearchFind(c.get("/api/search/threads?q="+tok+"&hits=2").Want(200).Arr(), tid)
		return hit != nil
	})
	assertShape(t, "search result", hit, mcSearchResultShape)
	if hit["workspaceId"] != wsA["id"] || hit["workspaceName"] != wsA["name"] || hit["model"] != model {
		t.Fatalf("search result metadata %v", hit)
	}
	if mc := hit["matchCount"].(float64); mc < 1 {
		t.Fatalf("matchCount %v", mc)
	}
	if msgs := hit["messages"].([]any); len(msgs) < 1 {
		t.Fatalf("matching thread returned no messages")
	}
	hits, _ := hit["hits"].([]any)
	if len(hits) < 1 || len(hits) > 2 || !strings.Contains(strings.ToLower(str(dig(hits[0], "snippet"))), tok) {
		t.Fatalf("hits %v", hits)
	}
	// Without hits= there is no hits key.
	if r := mcSearchFind(c.get("/api/search/threads?q="+tok).Want(200).Arr(), tid); r == nil || r["hits"] != nil {
		t.Fatalf("search without hits: %v", r)
	}

	// Workspace scope.
	if mcSearchFind(c.get("/api/search/threads?q="+tok+"&workspaceId="+esc(str(wsA["id"]))).Want(200).Arr(), tid) == nil {
		t.Fatal("thread missing from its own workspace's search")
	}
	if mcSearchFind(c.get("/api/search/threads?q="+tok+"&workspaceId="+esc(str(wsB["id"]))).Want(200).Arr(), tid) != nil {
		t.Fatal("thread leaked into another workspace's search")
	}

	// Title match on a thread with messages (imported messages are not in
	// the FTS index, so this is a title-only hit): matchCount 1, first
	// messages included.
	titleTok := mcToken("cttitle")
	imp := mcToken("ctsi")
	mcImportThread(t, c, map[string]any{"id": imp, "title": "About " + strings.ToUpper(titleTok), "messages": mcConversation(imp+"m", "hello", "hi", "more")})
	r := mcSearchFind(c.get("/api/search/threads?q="+titleTok).Want(200).Arr(), imp)
	if r == nil {
		t.Fatal("case-insensitive title match not found")
	}
	assertShape(t, "title match", r, obj{"matchCount": float64(1)})
	if n := len(r["messages"].([]any)); n != 3 {
		t.Fatalf("title match messages %d, want the first 3", n)
	}

	// A title match on a thread with no messages is dropped, unless
	// metadataOnly=1.
	emptyTok := mcToken("ctempty")
	empty := ctThread(t, c, map[string]any{"title": "Empty " + emptyTok})
	if mcSearchFind(c.get("/api/search/threads?q="+emptyTok).Want(200).Arr(), str(empty["id"])) != nil {
		t.Fatal("empty thread with a title match was returned")
	}
	r = mcSearchFind(c.get("/api/search/threads?q="+emptyTok+"&metadataOnly=1").Want(200).Arr(), str(empty["id"]))
	if r == nil {
		t.Fatal("metadataOnly title match missing")
	}
	assertShape(t, "metadataOnly", r, obj{"matchCount": float64(1), "messages": arr{}})
	if len(r["messages"].([]any)) != 0 {
		t.Fatalf("metadataOnly returned messages")
	}
	if r := mcSearchFind(c.get("/api/search/threads?q="+tok+"&metadataOnly=1").Want(200).Arr(), tid); r == nil || len(r["messages"].([]any)) != 0 {
		t.Fatalf("metadataOnly content match: %v", r)
	}

	// limit caps the list; nothing matching → [].
	if n := len(c.get("/api/search/threads?q=ct&limit=1").Want(200).Arr()); n > 1 {
		t.Fatalf("limit=1 returned %d", n)
	}
	if n := len(c.get("/api/search/threads?q=" + mcToken("ctnone")).Want(200).Arr()); n != 0 {
		t.Fatalf("no-match search returned %d results", n)
	}
}
