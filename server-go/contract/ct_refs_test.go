//go:build contract

package contract

import (
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// References (@-objects): kinds, search, resolve, scratch references,
// snippets, manual links and the link graph, recipes, time clues and the
// temporal index, in-place translation. LLM-backed routes use the mock tool
// model. date-calendar is covered for validation only: a valid range reads
// the macOS calendar (a GUI permission prompt).

var scratchShape = obj{
	"id": "string", "uri": "string", "kind": "string", "label": "string", "payload": "object",
	"threadId": "string|null", "workspaceId": "string|null", "createdAt": "string", "expiresAt": "string|null",
	"expiredAt": "string|null", "promotedUri": "string|null", "citedAt": "string|null",
}

var snippetRowShape = obj{
	"id": "string", "thread_id": "string", "message_id": "string|null", "slot_id": "string|null",
	"text": "string", "text_hash": "string", "title": "string|null", "created_at": "string",
}

// refEvent matches a /ws/threads broadcast of type typ whose data[key] is val.
func refEvent(typ, key, val string) func(map[string]any) bool {
	return func(m map[string]any) bool { return m["type"] == typ && dig(m, "data", key) == val }
}

// todayRange is the rangeId of the current UTC day.
func todayRange() string {
	now := time.Now().UTC()
	return now.Format("2006-01-02") + ".." + now.Add(24*time.Hour).Format("2006-01-02") + "~UTC"
}

// userMessageIDs returns the ids of tid's user messages, oldest first.
func userMessageIDs(t *testing.T, c *ctClient, tid string) []string {
	t.Helper()
	var ids []string
	for _, m := range c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr() {
		if dig(m, "message", "role") == "user" {
			ids = append(ids, str(dig(m, "id")))
		}
	}
	return ids
}

// refThread makes a thread on the mock model and runs one turn with text.
func refThread(t *testing.T, c *ctClient, ws *ctWS, model, text string, extra map[string]any) string {
	t.Helper()
	body := map[string]any{"model": model}
	for k, v := range extra {
		body[k] = v
	}
	tid := str(ctThread(t, c, body)["id"])
	turnEvents(t, ws, generate(t, ws, tid, model, text), tid)
	return tid
}

func TestCtRefsKindsSearchResolve(t *testing.T) {
	c := newClient(t)
	w := ctWorkspace(t, c, ctTempDir(t))
	wid, wname := str(w["id"]), str(w["name"])
	puri := "alma://project/" + wid

	// route: GET /api/refs/kinds
	kinds := c.get("/api/refs/kinds").Want(200).Obj()
	assertShape(t, "kinds", kinds, obj{"kinds": arr{obj{"kind": "string", "label": "string", "prefixes": arr{"string"}, "order": "number", "scope": "string", "available": "bool"}}})
	seen := map[string]bool{}
	for _, k := range kinds["kinds"].([]any) {
		seen[str(dig(k, "kind"))] = true
	}
	for _, k := range []string{"date", "scratch", "file", "project", "thread", "snippet", "skill", "agent", "prompt"} {
		if !seen[k] {
			t.Errorf("kind %q missing from %v", k, seen)
		}
	}

	// route: GET /api/refs/search
	sr := c.get("/api/refs/search?q=" + esc(wname) + "&kinds=project").Want(200).Obj()
	assertShape(t, "search", sr, obj{"query": wname, "results": arr{obj{
		"uri": "string", "kind": "project", "id": "string", "title": "string", "subtitle?": "string|null", "score": "number", "meta?": "object",
	}}})
	if dig(sr, "results", 0, "uri") != puri || dig(sr, "results", 0, "title") != wname {
		t.Fatalf("search for the workspace name = %v", sr)
	}
	if r := c.get("/api/refs/search?query=" + esc(wname) + "&kind=thread").Want(200).Obj(); len(r["results"].([]any)) != 0 {
		t.Fatalf("kind=thread returned a project: %v", r)
	}

	// route: GET /api/refs/resolve
	wsWantErr(t, c.get("/api/refs/resolve"), 400, "uri is required")
	wsWantErr(t, c.get("/api/refs/resolve?uri=nope"), 400, "Not a reference URI: nope")
	missing := c.get("/api/refs/resolve?uri=" + esc("alma://thread/ct-no-such-thread")).Want(200).Obj()
	// NODE-BUG: the handler's 404 'not found' branch is unreachable for
	// well-formed URIs — a missing object resolves to exists:false.
	assertShape(t, "resolve missing", missing, obj{"uri": "alma://thread/ct-no-such-thread", "kind": "thread", "id": "ct-no-such-thread", "exists": false, "title": "string", "summary": "string"})
	pr := c.get("/api/refs/resolve?uri=" + esc(puri)).Want(200).Obj()
	assertShape(t, "resolve project", pr, obj{
		"uri": puri, "kind": "project", "id": wid, "exists": true, "title": wname, "subtitle": "string", "summary": "string",
		"payload": obj{"id": wid, "name": wname, "path": "string", "threads": "array", "card": "null", "config": "null"},
		"actions": arr{"string"}, "nav?": "object", "updatedAt?": "number",
	})

	// route: POST /api/refs/resolve
	wsWantErr(t, c.post("/api/refs/resolve", map[string]any{}), 400, "uri is required")
	if r := c.post("/api/refs/resolve", map[string]any{"uri": puri}).Want(200).Obj(); r["exists"] != true || r["id"] != wid {
		t.Fatalf("POST resolve {uri} = %v", r)
	}
	many := c.post("/api/refs/resolve", map[string]any{"uris": []string{puri, "bogus", "alma://thread/ct-no-such-thread"}}).Want(200).Obj()
	res, _ := many["results"].([]any)
	if len(res) != 2 || dig(res, 0, "uri") != puri || dig(res, 1, "exists") != false {
		t.Fatalf("resolve many (invalid uris dropped) = %v", many)
	}
}

func TestCtRefsScratch(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")
	tid := str(ctThread(t, c, nil)["id"])

	// route: POST /api/refs/scratch
	wsWantErr(t, c.post("/api/refs/scratch", map[string]any{"kind": "text"}), 400, "kind and payload are required")
	wsWantErr(t, c.post("/api/refs/scratch", map[string]any{"payload": map[string]any{"text": "x"}}), 400, "kind and payload are required")
	mark := ws.mark()
	txt := c.post("/api/refs/scratch", map[string]any{"kind": "text", "payload": map[string]any{"text": "ct scratch passage"}}).Want(200).Obj()
	assertShape(t, "scratch text", txt, scratchShape)
	sid := str(txt["id"])
	t.Cleanup(func() { c.del("/api/refs/scratch/" + esc(sid)) })
	if !strings.HasPrefix(sid, "scr-") || txt["uri"] != "alma://scratch/"+sid || txt["kind"] != "text" || txt["label"] != "ct scratch passage" ||
		dig(txt, "payload", "text") != "ct scratch passage" || txt["expiresAt"] == nil {
		t.Fatalf("scratch text = %v", txt)
	}
	ev := ws.waitFor(mark, 5*time.Second, "scratch_refs_changed created", func(m map[string]any) bool {
		return m["type"] == "scratch_refs_changed" && dig(m, "data", "reason") == "created" && dig(m, "data", "ids", 0) == sid
	})
	assertShape(t, "scratch_refs_changed", ev["data"], obj{"reason": "created", "ids": arr{"string"}})

	img := c.post("/api/refs/scratch", map[string]any{"kind": "image", "payload": map[string]any{"url": "data:image/png;base64,iVBORw0KGgo=", "filename": "ct.png"}}).Want(200).Obj()
	assertShape(t, "scratch image", img, scratchShape)
	iid := str(img["id"])
	t.Cleanup(func() { c.del("/api/refs/scratch/" + esc(iid)) })
	assertShape(t, "image payload", img["payload"], obj{"url": "string", "filename": "ct.png", "mediaType": "image/png", "path": "string"})

	// route: GET /api/refs/scratch
	list := c.get("/api/refs/scratch").Want(200).Obj()
	assertShape(t, "scratch list", list, obj{"items": arr{scratchShape}})
	if !containsID(list["items"].([]any), sid) || !containsID(list["items"].([]any), iid) {
		t.Fatalf("scratch list misses %s/%s", sid, iid)
	}
	if r := c.get("/api/refs/resolve?uri=" + esc("alma://scratch/"+sid)).Want(200).Obj(); r["exists"] != true || r["kind"] != "scratch" {
		t.Fatalf("resolve scratch = %v", r)
	}

	// route: POST /api/refs/scratch/:id/promote
	wsWantErr(t, c.post("/api/refs/scratch/scr-ct-nope/promote", map[string]any{}), 400, "Reference not found")
	wsWantErr(t, c.post("/api/refs/scratch/"+esc(sid)+"/promote", map[string]any{}), 400, "Open a conversation first: a kept passage becomes a snippet of that conversation")
	mark = ws.mark()
	pr := c.post("/api/refs/scratch/"+esc(sid)+"/promote", map[string]any{"threadId": tid}).Want(200).Obj()
	assertShape(t, "promote text", pr, obj{"uri": "string", "label": "ct scratch passage", "scratch": scratchShape})
	snipURI := str(pr["uri"])
	if !strings.HasPrefix(snipURI, "alma://snippet/") {
		t.Fatalf("promoted text uri = %v", snipURI)
	}
	snipID := strings.TrimPrefix(snipURI, "alma://snippet/")
	t.Cleanup(func() { c.del("/api/refs/snippets/" + esc(snipID)) })
	ws.waitFor(mark, 5*time.Second, "scratch_refs_changed promoted", func(m map[string]any) bool {
		return m["type"] == "scratch_refs_changed" && dig(m, "data", "reason") == "promoted" && dig(m, "data", "ids", 0) == sid
	})
	ws.waitFor(mark, 5*time.Second, "reference_snippet_created (promote)", refEvent("reference_snippet_created", "uri", snipURI))
	if r := c.get("/api/refs/resolve?uri=" + esc(snipURI)).Want(200).Obj(); r["exists"] != true || r["body"] != "ct scratch passage" {
		t.Fatalf("promoted snippet = %v", r)
	}
	// Promoting again returns the same object.
	if again := c.post("/api/refs/scratch/"+esc(sid)+"/promote", map[string]any{"threadId": tid}).Want(200).Obj(); again["uri"] != snipURI {
		t.Fatalf("second promote = %v", again)
	}
	for _, it := range c.get("/api/refs/scratch").Want(200).Obj()["items"].([]any) {
		if dig(it, "id") == sid && dig(it, "promotedUri") != snipURI {
			t.Fatalf("promotedUri not persisted: %v", it)
		}
	}
	// A kept image is the scratch object itself and stops expiring.
	ip := c.post("/api/refs/scratch/"+esc(iid)+"/promote", map[string]any{}).Want(200).Obj()
	if ip["uri"] != img["uri"] || dig(ip, "scratch", "uri") != img["uri"] {
		t.Fatalf("promote image = %v", ip)
	}
	for _, it := range c.get("/api/refs/scratch").Want(200).Obj()["items"].([]any) {
		if dig(it, "id") == iid && (dig(it, "expiresAt") != nil || dig(it, "promotedUri") != img["uri"]) {
			t.Fatalf("kept image = %v", it)
		}
	}

	// route: DELETE /api/refs/scratch/:id
	mark = ws.mark()
	assertShape(t, "delete scratch", c.del("/api/refs/scratch/"+esc(sid)).Want(200).Obj(), obj{"ok": true})
	ws.waitFor(mark, 5*time.Second, "scratch_refs_changed deleted", func(m map[string]any) bool {
		return m["type"] == "scratch_refs_changed" && dig(m, "data", "reason") == "deleted" && dig(m, "data", "ids", 0) == sid
	})
	assertShape(t, "delete scratch again", c.del("/api/refs/scratch/"+esc(sid)).Want(200).Obj(), obj{"ok": false})
	if containsID(c.get("/api/refs/scratch").Want(200).Obj()["items"].([]any), sid) {
		t.Fatal("deleted scratch still listed")
	}
}

func TestCtRefsSnippets(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")
	th := ctThread(t, c, nil)
	tid, ttitle := str(th["id"]), str(th["title"])
	text := "ct snippet " + uniq("body")

	// route: POST /api/refs/snippets
	wsWantErr(t, c.post("/api/refs/snippets", map[string]any{"threadId": tid}), 400, "threadId and text are required")
	wsWantErr(t, c.post("/api/refs/snippets", map[string]any{"text": "x"}), 400, "threadId and text are required")
	mark := ws.mark()
	sn := c.post("/api/refs/snippets", map[string]any{"threadId": tid, "text": text}).Want(200).Obj()
	assertShape(t, "snippet", sn, obj{"uri": "string", "id": "string", "row": snippetRowShape})
	sid, suri := str(sn["id"]), str(sn["uri"])
	t.Cleanup(func() { c.del("/api/refs/snippets/" + esc(sid)) })
	if suri != "alma://snippet/"+sid || !strings.HasPrefix(sid, "snip-") || dig(sn, "row", "thread_id") != tid || dig(sn, "row", "text") != text {
		t.Fatalf("snippet = %v", sn)
	}
	ev := ws.waitFor(mark, 5*time.Second, "reference_snippet_created", refEvent("reference_snippet_created", "id", sid))
	assertShape(t, "reference_snippet_created", ev["data"], obj{"uri": suri, "id": sid, "threadId": tid})

	// route: GET /api/refs/snippets
	ls := c.get("/api/refs/snippets?threadId=" + esc(tid)).Want(200).Obj()
	assertShape(t, "snippets", ls, obj{"snippets": arr{snippetRowShape}})
	if len(ls["snippets"].([]any)) != 1 || dig(ls, "snippets", 0, "id") != sid {
		t.Fatalf("snippets of the thread = %v", ls)
	}
	if !containsID(c.get("/api/refs/snippets?q=" + esc(text)).Want(200).Obj()["snippets"].([]any), sid) {
		t.Fatal("q filter misses the snippet")
	}
	if n := len(c.get("/api/refs/snippets?q=" + esc("ct-no-such-snippet-text")).Want(200).Obj()["snippets"].([]any)); n != 0 {
		t.Fatalf("q filter for nothing = %d", n)
	}
	rs := c.get("/api/refs/resolve?uri=" + esc(suri)).Want(200).Obj()
	assertShape(t, "resolve snippet", rs, obj{
		"uri": suri, "kind": "snippet", "id": sid, "exists": true, "title": text, "subtitle": `from "` + ttitle + `"`,
		"summary": "string", "body": text, "payload": obj{"threadId": tid}, "nav": obj{"threadId": tid}, "updatedAt": "number",
	})

	// route: PATCH /api/refs/snippets/:id
	wsWantErr(t, c.patch("/api/refs/snippets/"+esc(sid), map[string]any{}), 400, "title is required")
	wsWantErr(t, c.patch("/api/refs/snippets/snip-ct-nope", map[string]any{"title": "x"}), 404, "Snippet not found")
	mark = ws.mark()
	pt := c.patch("/api/refs/snippets/"+esc(sid), map[string]any{"title": "ct titled"}).Want(200).Obj()
	assertShape(t, "rename", pt, obj{"uri": suri, "id": sid, "title": "ct titled"})
	ev = ws.waitFor(mark, 5*time.Second, "reference_snippet_updated", refEvent("reference_snippet_updated", "id", sid))
	assertShape(t, "reference_snippet_updated", ev["data"], obj{"uri": suri, "id": sid, "title": "ct titled"})
	if r := c.get("/api/refs/resolve?uri=" + esc(suri)).Want(200).Obj(); r["title"] != "ct titled" {
		t.Fatalf("rename not visible through resolve: %v", r)
	}
	if dig(c.get("/api/refs/snippets?threadId="+esc(tid)).Want(200).Obj(), "snippets", 0, "title") != "ct titled" {
		t.Fatal("rename not persisted")
	}

	// route: DELETE /api/refs/snippets/:id
	assertShape(t, "delete snippet", c.del("/api/refs/snippets/"+esc(sid)).Want(200).Obj(), obj{"ok": true})
	assertShape(t, "delete snippet again", c.del("/api/refs/snippets/"+esc(sid)).Want(200).Obj(), obj{"ok": false})
	if r := c.get("/api/refs/resolve?uri=" + esc(suri)).Want(200).Obj(); r["exists"] != false {
		t.Fatalf("deleted snippet resolves: %v", r)
	}
	if n := len(c.get("/api/refs/snippets?threadId=" + esc(tid)).Want(200).Obj()["snippets"].([]any)); n != 0 {
		t.Fatalf("snippets after delete = %d", n)
	}
}

func TestCtRefsFromTurns(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	ctPatchSettings(t, c, map[string]any{"toolModel": map[string]any{"model": model}})
	// The excerpt prompts quote the turn, so they are matched first.
	llm.On(bodyHas("You name saved conversation excerpts"), mockllm.Reply{Text: "CT Excerpt Title"})
	llm.On(bodyHas("Summarize the following saved conversation excerpt"), mockllm.Reply{Text: "CT summary sentence."})
	llm.On(mockllm.MatchUserText("ct-turn-question"), mockllm.Reply{Text: "ct turn answer"})
	tid := refThread(t, c, ws, model, "ct-turn-question please", nil)
	uid := userMessageIDs(t, c, tid)
	if len(uid) != 1 {
		t.Fatalf("user messages = %v", uid)
	}

	// route: POST /api/refs/snippets/from-turns
	wsWantErr(t, c.post("/api/refs/snippets/from-turns", map[string]any{"threadId": tid}), 400, "threadId and anchorMessageIds are required")
	wsWantErr(t, c.post("/api/refs/snippets/from-turns", map[string]any{"threadId": tid, "anchorMessageIds": []string{}}), 400, "threadId and anchorMessageIds are required")
	wsWantErr(t, c.post("/api/refs/snippets/from-turns", map[string]any{"threadId": tid, "anchorMessageIds": []string{"ct-nope"}}), 400,
		"No matching turns — pass the ids of user messages on the active path")

	mark := ws.mark()
	ft := c.post("/api/refs/snippets/from-turns", map[string]any{"threadId": tid, "anchorMessageIds": uid, "aiSummary": true}).Want(200).Obj()
	assertShape(t, "from-turns", ft, obj{"uri": "string", "id": "string", "title": "CT Excerpt Title", "summaryIncluded": true, "turnCount": float64(1)})
	fid := str(ft["id"])
	t.Cleanup(func() { c.del("/api/refs/snippets/" + esc(fid)) })
	ws.waitFor(mark, 5*time.Second, "reference_snippet_created (from-turns)", refEvent("reference_snippet_created", "id", fid))
	body := str(c.get("/api/refs/resolve?uri=" + esc(str(ft["uri"]))).Want(200).Obj()["body"])
	for _, want := range []string{"CT summary sentence.", "ct-turn-question please", "ct turn answer"} {
		if !strings.Contains(body, want) {
			t.Fatalf("snippet body misses %q:\n%s", want, body)
		}
	}
	// An explicit title wins and no model is asked; without aiSummary nothing is prepended.
	ex := c.post("/api/refs/snippets/from-turns", map[string]any{"threadId": tid, "anchorMessageIds": uid, "title": "ct explicit"}).Want(200).Obj()
	t.Cleanup(func() { c.del("/api/refs/snippets/" + esc(str(ex["id"]))) })
	if ex["title"] != "ct explicit" || ex["summaryIncluded"] != false {
		t.Fatalf("from-turns with title = %v", ex)
	}
}

func TestCtRefsLinksGraph(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	w := ctWorkspace(t, c, ctTempDir(t))
	wid, wname := str(w["id"]), str(w["name"])
	puri := "alma://project/" + wid
	sn := c.post("/api/refs/snippets", map[string]any{"threadId": str(ctThread(t, c, nil)["id"]), "text": "ct link source"}).Want(200).Obj()
	suri := str(sn["uri"])
	t.Cleanup(func() { c.del("/api/refs/snippets/" + esc(str(sn["id"]))) })

	// route: POST /api/refs/link
	wsWantErr(t, c.post("/api/refs/link", map[string]any{"fromUri": suri}), 400, "fromUri and toUri are required")
	wsWantErr(t, c.post("/api/refs/link", map[string]any{"fromUri": suri, "toUri": "nope"}), 400, "Both endpoints must be reference URIs")
	mark := ws.mark()
	assertShape(t, "link", c.post("/api/refs/link", map[string]any{"fromUri": suri, "toUri": puri, "label": "ct label"}).Want(200).Obj(), obj{"ok": true})
	t.Cleanup(func() { c.post("/api/refs/unlink", map[string]any{"fromUri": suri, "toUri": puri}) })
	ev := ws.waitFor(mark, 5*time.Second, "reference_link_changed link", refEvent("reference_link_changed", "fromUri", suri))
	assertShape(t, "reference_link_changed", ev["data"], obj{"fromUri": suri, "toUri": puri, "op": "link"})

	// route: GET /api/refs/related
	wsWantErr(t, c.get("/api/refs/related"), 400, "uri is required")
	assertShape(t, "related", c.get("/api/refs/related?uri="+esc(suri)).Want(200).Obj(), obj{"uri": suri, "related": arr{obj{
		"uri": puri, "kind": "project", "title": wname, "exists": true, "source": "manual", "direction": "out", "label": "ct label",
	}}})
	assertShape(t, "related (other end)", c.get("/api/refs/related?uri="+esc(puri)).Want(200).Obj(), obj{"uri": puri, "related": arr{obj{
		"uri": suri, "kind": "snippet", "source": "manual", "direction": "in",
	}}})
	// route: GET /api/refs/outlinks
	wsWantErr(t, c.get("/api/refs/outlinks"), 400, "uri is required")
	assertShape(t, "outlinks", c.get("/api/refs/outlinks?uri="+esc(suri)).Want(200).Obj(), obj{"uri": suri, "outlinks": arr{obj{"uri": puri, "kind": "project", "label": "ct label"}}})
	// route: GET /api/refs/graph
	wsWantErr(t, c.get("/api/refs/graph"), 400, "uri is required")
	g := c.get("/api/refs/graph?uri=" + esc(suri)).Want(200).Obj()
	assertShape(t, "graph", g, obj{
		"nodes": arr{obj{"uri": "string", "kind": "string", "title": "string", "exists": "bool"}},
		"edges": arr{obj{"from": suri, "to": puri, "threadId": "string", "messageId": "string", "createdAt": "string"}},
	})
	if len(g["nodes"].([]any)) != 2 || len(g["edges"].([]any)) != 1 {
		t.Fatalf("graph = %v", g)
	}
	// route: POST /api/refs/backlink-counts
	assertShape(t, "backlink-counts", c.post("/api/refs/backlink-counts", map[string]any{"uris": []string{puri}}).Want(200).Obj(), obj{"counts": obj{puri: float64(1)}})
	assertShape(t, "backlink-counts (no uris)", c.post("/api/refs/backlink-counts", map[string]any{}).Want(200).Obj(), obj{"counts": obj{}})
	// route: GET /api/refs/recent
	rec := c.get("/api/refs/recent?kind=project&limit=200").Want(200).Obj()
	assertShape(t, "recent", rec, obj{"items": arr{obj{"uri": "string", "kind": "project", "label": "string|null", "count": "number", "lastAt": "string"}}})
	found := false
	for _, it := range rec["items"].([]any) {
		if dig(it, "uri") == puri {
			found = dig(it, "count") == float64(1) && dig(it, "label") == "ct label"
		}
	}
	if !found {
		t.Fatalf("recent misses the linked project: %v", rec)
	}

	// A user message that mentions the project is a backlink.
	tid := refThread(t, c, ws, model, "see @["+wname+"]("+puri+") for ct-backlink", map[string]any{"workspaceId": wid})
	// route: GET /api/refs/backlinks
	wsWantErr(t, c.get("/api/refs/backlinks"), 400, "uri is required")
	var bl map[string]any
	ctEventually(t, "backlink from the message", func() bool {
		bl = c.get("/api/refs/backlinks?uri=" + esc(puri)).Want(200).Obj()
		return len(bl["backlinks"].([]any)) == 1
	})
	assertShape(t, "backlinks", bl, obj{"uri": puri, "backlinks": arr{obj{
		"fromUri": "string", "threadId": tid, "threadTitle?": "string", "messageId": "string", "slotId": "string",
		"role": "user", "excerpt": "string", "createdAt": "string",
	}}})
	if !strings.Contains(str(dig(bl, "backlinks", 0, "excerpt")), "ct-backlink") {
		t.Fatalf("excerpt = %v", dig(bl, "backlinks", 0, "excerpt"))
	}
	from := str(dig(bl, "backlinks", 0, "fromUri"))
	assertShape(t, "message outlinks", c.get("/api/refs/outlinks?uri="+esc(from)).Want(200).Obj(), obj{"uri": from, "outlinks": arr{obj{"uri": puri, "kind": "project", "label": "string|null"}}})
	if n := c.post("/api/refs/backlink-counts", map[string]any{"uris": []string{puri}}).Want(200).Obj(); dig(n, "counts", puri) != float64(2) {
		t.Fatalf("counts with a message mention = %v", n)
	}

	// route: POST /api/refs/reindex
	assertShape(t, "reindex thread", c.post("/api/refs/reindex", map[string]any{"threadId": tid}).Want(200).Obj(), obj{"threadId": tid, "links": float64(1)})
	if n := len(c.get("/api/refs/backlinks?uri=" + esc(puri)).Want(200).Obj()["backlinks"].([]any)); n != 1 {
		t.Fatalf("backlinks after reindex = %d", n)
	}
	assertShape(t, "reindex all", c.post("/api/refs/reindex", map[string]any{}).Want(200).Obj(), obj{
		"messages": "object", "bodies": obj{"prompts": "number", "memories": "number", "snippets": "number", "skills": "number", "agents": "number"},
	})

	// route: GET /api/refs/context
	wsWantErr(t, c.get("/api/refs/context"), 400, "threadId is required")
	wsWantErr(t, c.get("/api/refs/context?threadId=ct-no-such-thread"), 404, "thread not found")
	cx := c.get("/api/refs/context?threadId=" + esc(tid)).Want(200).Obj()
	assertShape(t, "context", cx, obj{"threadId": tid, "context": "string"})
	if s := str(cx["context"]); !strings.Contains(s, "<referenced_objects") || !strings.Contains(s, puri) {
		t.Fatalf("context = %q", s)
	}

	// route: POST /api/refs/open
	wsWantErr(t, c.post("/api/refs/open", map[string]any{}), 400, "valid uri is required")
	wsWantErr(t, c.post("/api/refs/open", map[string]any{"uri": "nope"}), 400, "valid uri is required")
	mark = ws.mark()
	assertShape(t, "open", c.post("/api/refs/open", map[string]any{"uri": puri, "threadId": tid}).Want(200).Obj(), obj{"ok": true})
	ev = ws.waitFor(mark, 5*time.Second, "reference_open", refEvent("reference_open", "uri", puri))
	assertShape(t, "reference_open", ev["data"], obj{"uri": puri, "threadId": tid})

	// route: POST /api/refs/unlink
	wsWantErr(t, c.post("/api/refs/unlink", map[string]any{"toUri": puri}), 400, "fromUri and toUri are required")
	mark = ws.mark()
	assertShape(t, "unlink", c.post("/api/refs/unlink", map[string]any{"fromUri": suri, "toUri": puri}).Want(200).Obj(), obj{"ok": true})
	ev = ws.waitFor(mark, 5*time.Second, "reference_link_changed unlink", func(m map[string]any) bool {
		return refEvent("reference_link_changed", "fromUri", suri)(m) && dig(m, "data", "op") == "unlink"
	})
	assertShape(t, "reference_link_changed unlink", ev["data"], obj{"fromUri": suri, "toUri": puri, "op": "unlink"})
	assertShape(t, "unlink again", c.post("/api/refs/unlink", map[string]any{"fromUri": suri, "toUri": puri}).Want(200).Obj(), obj{"ok": false})
	wantEmpty(t, "related after unlink", c.get("/api/refs/related?uri=" + esc(suri)).Want(200).Obj()["related"])
	wantEmpty(t, "outlinks after unlink", c.get("/api/refs/outlinks?uri=" + esc(suri)).Want(200).Obj()["outlinks"])
}

func TestCtRefsRecipes(t *testing.T) {
	c := newClient(t)
	tid := str(ctThread(t, c, nil)["id"])

	// route: GET /api/refs/recipes
	wsWantErr(t, c.get("/api/refs/recipes"), 400, "threadId is required")
	r := c.get("/api/refs/recipes?threadId=" + esc(tid)).Want(200).Obj()
	assertShape(t, "recipes", r, obj{"threadId": tid, "open": arr{}, "all": arr{obj{
		"id": "string", "title": "string", "slots": arr{obj{"key": "string", "label": "string", "filled": false}},
	}}})
	wantEmpty(t, "open recipes", r["open"])
	if dig(r, "all", 0, "id") != "repeatable-doc-task" {
		t.Fatalf("recipes = %v", r)
	}

	// route: POST /api/refs/recipes/state
	const msg = "threadId, recipeId and state (dismissed|extracted) are required"
	wsWantErr(t, c.post("/api/refs/recipes/state", map[string]any{"threadId": tid, "recipeId": "repeatable-doc-task"}), 400, msg)
	wsWantErr(t, c.post("/api/refs/recipes/state", map[string]any{"threadId": tid, "recipeId": "repeatable-doc-task", "state": "open"}), 400, msg)
	wsWantErr(t, c.post("/api/refs/recipes/state", map[string]any{"recipeId": "repeatable-doc-task", "state": "dismissed"}), 400, msg)
	assertShape(t, "recipes state", c.post("/api/refs/recipes/state", map[string]any{"threadId": tid, "recipeId": "repeatable-doc-task", "state": "dismissed"}).Want(200).Obj(), obj{"ok": true})
	assertShape(t, "recipes state extracted", c.post("/api/refs/recipes/state", map[string]any{"threadId": tid, "recipeId": "mcp-pipeline", "state": "extracted"}).Want(200).Obj(), obj{"ok": true})
	c.get("/api/refs/recipes?threadId=" + esc(tid)).Want(200)
}

func TestCtRefsTimeClues(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")
	today := todayRange()
	day := today[:10]

	// route: GET /api/refs/time-clues
	wsWantErr(t, c.get("/api/refs/time-clues"), 400, "Valid range and offset required")
	wsWantErr(t, c.get("/api/refs/time-clues?rangeId=nope"), 400, "Valid range and offset required")
	wsWantErr(t, c.get("/api/refs/time-clues?rangeId="+esc(today)+"&offset=-1"), 400, "Valid range and offset required")
	tc := c.get("/api/refs/time-clues?rangeId=" + esc(today)).Want(200).Obj()
	assertShape(t, "time-clues", tc, obj{
		"clues": "array", "unread": "number", "hasMore": "bool", "nextOffset": "number|null", "coverage": "string",
		"allHistoryIndexed": "bool", "scheduled": "array",
	})
	// Scheduled one-shots ride on the first page only.
	if p := c.get("/api/refs/time-clues?rangeId=" + esc(today) + "&offset=50").Want(200).Obj(); len(p["scheduled"].([]any)) != 0 {
		t.Fatalf("offset page carries scheduled items: %v", p)
	}

	// route: GET /api/refs/time-clues/days
	wsWantErr(t, c.get("/api/refs/time-clues/days"), 400, "Valid range of at most 62 days required")
	wsWantErr(t, c.get("/api/refs/time-clues/days?rangeId="+esc("2026-01-01..2026-04-01~UTC")), 400, "Valid range of at most 62 days required")
	assertShape(t, "time-clue days", c.get("/api/refs/time-clues/days?rangeId="+esc("2026-01-01..2026-02-01~UTC")).Want(200).Obj(), obj{"clueDays": "array", "cronDays": "array"})

	// route: POST /api/refs/time-clues/seen
	const seenMsg = "Valid range and up to 50 clue IDs required"
	wsWantErr(t, c.post("/api/refs/time-clues/seen", map[string]any{"rangeId": today}), 400, seenMsg)
	wsWantErr(t, c.post("/api/refs/time-clues/seen", map[string]any{"rangeId": "nope", "ids": []string{}}), 400, seenMsg)
	wsWantErr(t, c.post("/api/refs/time-clues/seen", map[string]any{"rangeId": today, "ids": make([]string, 51)}), 400, seenMsg)
	wsWantErr(t, c.post("/api/refs/time-clues/seen", map[string]any{"rangeId": today, "ids": []any{1}}), 400, seenMsg)
	wsWantErr(t, c.post("/api/refs/time-clues/seen", map[string]any{"rangeId": "2020-01-01..2020-01-02~UTC", "ids": []string{}}), 400,
		"Seen receipts require the current local day, not past or future dates")
	mark := ws.mark()
	assertShape(t, "seen", c.post("/api/refs/time-clues/seen", map[string]any{"rangeId": today, "ids": []string{"ct-no-such-clue"}}).Want(200).Obj(), obj{"ok": true})
	ws.waitFor(mark, 5*time.Second, "time_clues_seen", refEvent("time_clues_seen", "day", day))

	// route: POST /api/refs/time-clues/ignore
	wsWantErr(t, c.post("/api/refs/time-clues/ignore", map[string]any{}), 400, "Clue ID required")
	wsWantErr(t, c.post("/api/refs/time-clues/ignore", map[string]any{"id": strings.Repeat("x", 65)}), 400, "Clue ID required")
	wsWantErr(t, c.post("/api/refs/time-clues/ignore", map[string]any{"id": "ct-no-such-clue"}), 404, "Clue not found")

	// route: GET /api/refs/date-calendar
	// Validation only: a valid range reads the system calendar.
	wsWantErr(t, c.get("/api/refs/date-calendar"), 400, "Valid absolute date range required")
	wsWantErr(t, c.get("/api/refs/date-calendar?rangeId=nope"), 400, "Valid absolute date range required")
	wsWantErr(t, c.get("/api/refs/date-calendar?rangeId="+esc("2020-01-01..2022-01-01~UTC")), 422, "Read valid calendar ranges of at most one year at a time")
}

func TestCtRefsTimeIndex(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	ctPatchSettings(t, c, map[string]any{"toolModel": map[string]any{"model": model}})

	const claim = "Shipped the ct-index report on 2026-11-02"
	llm.On(func(r *mockllm.Request) bool {
		return bodyHas("Extract dated work claims")(r) && strings.Contains(string(r.Body), "ct-index report")
	}, mockllm.Reply{Text: `[{"title":"Shipped ct-index report","quote":"` + claim + `","state":"completed","eventDate":"2026-11-02","dueDate":null,"completedDate":"2026-11-02"}]`})
	llm.On(func(r *mockllm.Request) bool {
		return bodyHas("Extract dated work claims")(r) && strings.Contains(string(r.Body), "ct-index invented")
	}, mockllm.Reply{Text: `[{"title":"x","quote":"words that are not in the message","state":"planned","eventDate":null,"dueDate":null,"completedDate":null}]`})
	tid := refThread(t, c, ws, model, claim+".", nil)

	// route: POST /api/refs/time-index
	const badMsg = "threadId and non-negative integer offsets required"
	wsWantErr(t, c.post("/api/refs/time-index", map[string]any{}), 400, badMsg)
	wsWantErr(t, c.post("/api/refs/time-index", map[string]any{"threadId": tid, "offset": -1}), 400, badMsg)
	wsWantErr(t, c.post("/api/refs/time-index", map[string]any{"threadId": tid, "chunkOffset": 1.5}), 400, badMsg)
	wsWantErr(t, c.post("/api/refs/time-index", map[string]any{"threadId": "ct-no-such-thread"}), 422, "Thread unavailable")
	wsWantErr(t, c.post("/api/refs/time-index", map[string]any{"threadId": tid, "offset": 2}), 422, "Message offset out of range")
	wsWantErr(t, c.post("/api/refs/time-index", map[string]any{"threadId": tid, "chunkOffset": 7}), 422, "Invalid original-text chunk offset")

	mark := ws.mark()
	ix := c.post("/api/refs/time-index", map[string]any{"threadId": tid}).Want(200).Obj()
	factShape := obj{"title": "Shipped ct-index report", "quote": claim, "state": "completed", "eventDate": "2026-11-02", "dueDate": "null", "completedDate": "2026-11-02"}
	assertShape(t, "time-index", ix, obj{
		"messageId": "string", "sourceUri": "string", "originalSentAt": "string", "originalTimeZone": "string",
		"modelDerived": true, "cached": false, "facts": arr{factShape}, "nextChunkOffset": "null", "nextOffset": float64(1), "nonTextPartsExcluded": false,
	})
	if len(ix["facts"].([]any)) != 1 || !strings.HasPrefix(str(ix["sourceUri"]), "alma://") {
		t.Fatalf("time-index = %v", ix)
	}
	ws.waitFor(mark, 5*time.Second, "time_clues_changed", refEvent("time_clues_changed", "threadId", tid))
	again := c.post("/api/refs/time-index", map[string]any{"threadId": tid, "offset": 0}).Want(200).Obj()
	if again["cached"] != true || again["messageId"] != ix["messageId"] || len(again["facts"].([]any)) != 1 {
		t.Fatalf("second time-index = %v", again)
	}
	// The assistant reply is not the user's own text.
	assertShape(t, "time-index assistant", c.post("/api/refs/time-index", map[string]any{"threadId": tid, "offset": 1}).Want(200).Obj(),
		obj{"skipped": true, "nextOffset": "null", "nextChunkOffset": "null", "reason": "not-human-authored", "facts": arr{}})

	// A quote that is not in the message is refused.
	tid2 := refThread(t, c, ws, model, "ct-index invented claims here", nil)
	wsWantErr(t, c.post("/api/refs/time-index", map[string]any{"threadId": tid2}), 422, "Semantic extraction quoted text that was not in the original source")
}

func TestCtRefsTranslate(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	ctPatchSettings(t, c, map[string]any{"toolModel": map[string]any{"model": model}})

	// route: POST /api/refs/translate
	wsWantErr(t, c.post("/api/refs/translate", map[string]any{}), 400, "segments are required")
	wsWantErr(t, c.post("/api/refs/translate", map[string]any{"segments": []any{1, 2}}), 400, "segments are required")
	tooMany := make([]string, 81)
	for i := range tooMany {
		tooMany[i] = "x"
	}
	const tooLong = "Selection too long to translate in place — select less text."
	wsWantErr(t, c.post("/api/refs/translate", map[string]any{"segments": tooMany}), 413, tooLong)
	wsWantErr(t, c.post("/api/refs/translate", map[string]any{"segments": []string{strings.Repeat("a", 12001)}}), 413, tooLong)
	// NODE-BUG (dead branch): the 503 'No tool model available' answer can
	// never happen — generateSmallText is always wired, so an unconfigured
	// tool model surfaces as the 502 below or a model error.

	llm.On(func(r *mockllm.Request) bool {
		return bodyHas("You translate user-selected passages into French")(r) && strings.Contains(string(r.Body), "ct-two")
	}, mockllm.Reply{Text: `["Bonjour ct-one","Monde ct-two"]`})
	llm.On(func(r *mockllm.Request) bool {
		return bodyHas("You translate user-selected passages into English")(r) && strings.Contains(string(r.Body), "ct-single")
	}, mockllm.Reply{Text: "Hello ct-single"})
	llm.On(func(r *mockllm.Request) bool {
		return bodyHas("You translate user-selected passages")(r) && strings.Contains(string(r.Body), "ct-bad")
	}, mockllm.Reply{Text: `["only one"]`})

	tr := c.post("/api/refs/translate", map[string]any{"segments": []string{"Hi ct-one", "World ct-two"}, "target": "French"}).Want(200).Obj()
	if got := strings.Join(toStrings(tr["translations"]), "|"); got != "Bonjour ct-one|Monde ct-two" {
		t.Fatalf("translations = %v", tr)
	}
	assertShape(t, "translate single (plain text)", c.post("/api/refs/translate", map[string]any{"segments": []string{"Hallo ct-single"}}).Want(200).Obj(),
		obj{"translations": arr{"Hello ct-single"}})
	wsWantErr(t, c.post("/api/refs/translate", map[string]any{"segments": []string{"a ct-bad", "b ct-bad"}}), 502, "Translation came back unusable — try again.")
}
