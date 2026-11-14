//go:build contract

package contract

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

var mcSuggestionShape = obj{
	"id": "string", "kind": "string", "workspaceId": "string|null", "threadIds": arr{"string"},
	"draft": obj{
		"name": "string", "brief": "string", "focus": "string",
		"threads":     arr{obj{"id": "string", "title": "string", "topic": "string"}},
		"conclusions": arr{"string"}, "location": "string", "revisions?": arr{obj{"at": "string", "feedback": "string"}},
	},
	"reason": "string", "status": "string", "createdAt": "string", "updatedAt": "string",
}

func mcSuggestionIn(list any, id string) bool {
	l, _ := list.([]any)
	for _, s := range l {
		if dig(s, "id") == id {
			return true
		}
	}
	return false
}

// TestProjectSuggestionsLifecycle drives the whole 项目草稿 line: two
// briefs sharing a concrete object (cluster gate lowered to 2 threads / 1
// day) make the clerk propose a project; the user revises, dismisses and
// accepts it.
func TestProjectSuggestionsLifecycle(t *testing.T) {
	c := newClient(t)
	llm := mcBriefPipeline(t, c)
	c.put("/api/thread-briefs/config", map[string]any{"autoTodo": false, "cluster": map[string]any{"threads": 2, "spread": 1}}).Want(200)

	obj1 := mcToken("ctobj")
	var tids []string
	for i, title := range []string{"first", "second"} {
		tid := mcToken("ctps")
		tids = append(tids, tid)
		mcImportThread(t, c, map[string]any{
			"id": tid, "title": title + " " + obj1,
			"messages": mcConversation(tid+"m", "Work on "+obj1+" part "+title, "Done."),
		})
		brief := map[string]any{
			"topic": "Topic " + title + " of " + obj1, "goal": "ship it",
			"objects":     []any{obj1, "code"},
			"conclusions": []any{"settled " + title},
			"followUp":    nil,
		}
		llm.On(mcBodyHas(mcBriefSystemMarker, "USER: Work on "+obj1+" part "+title), mockllm.Reply{Text: mcJSON(brief)})
		_ = i
	}
	llm.On(mcBodyHas("same concrete undertaking", obj1), mockllm.Reply{Text: mcJSON(map[string]any{
		"sameThing": true, "members": []any{1, 2}, "name": "Proj " + obj1, "brief": "The brief", "focus": "Now", "reason": "Both push " + obj1,
	})})
	llm.On(mcBodyHas("is now correcting you", obj1), mockllm.Reply{Text: mcJSON(map[string]any{
		"name": "Renamed " + obj1, "brief": "Better brief", "focus": "Later", "drop": []any{}, "reason": "user said so",
	})})

	ws := wsDial(t, "/ws/threads")
	mark := ws.mark()
	// One thread at a time: the second brief is what completes the cluster.
	c.post("/api/thread-briefs/backfill", map[string]any{"threadIds": []any{tids[0]}}).Want(200)
	ws.waitFor(mark, 30*time.Second, "brief of the first thread", func(m map[string]any) bool {
		return m["type"] == "thread_brief_updated" && dig(m, "data", "threadId") == tids[0]
	})
	c.post("/api/thread-briefs/backfill", map[string]any{"threadIds": []any{tids[1]}}).Want(200)
	ev := ws.waitFor(mark, 30*time.Second, "project_suggestion", func(m map[string]any) bool {
		return m["type"] == "project_suggestion" && strings.Contains(mcJSON(dig(m, "data", "threadIds")), tids[1])
	})
	sug := ev["data"].(map[string]any)
	assertShape(t, "project_suggestion", sug, mcSuggestionShape)
	assertShape(t, "project_suggestion values", sug, obj{
		"kind": "create", "workspaceId": nil, "status": "open", "reason": "Both push " + obj1,
		"draft": obj{"name": "Proj " + obj1, "brief": "The brief", "focus": "Now"},
	})
	if len(sug["threadIds"].([]any)) != 2 || len(dig(sug, "draft", "conclusions").([]any)) != 2 || str(dig(sug, "draft", "location")) == "" {
		t.Fatalf("suggestion %v", sug)
	}
	sid := str(sug["id"])

	// route: GET /api/project-suggestions
	list := c.get("/api/project-suggestions").Want(200).Obj()
	assertShape(t, "suggestions", list, obj{"suggestions": arr{mcSuggestionShape}})
	if !mcSuggestionIn(list["suggestions"], sid) {
		t.Fatalf("open suggestion %s not listed", sid)
	}

	// route: GET /api/project-suggestions/:id
	one := c.get("/api/project-suggestions/" + esc(sid)).Want(200).Obj()
	assertShape(t, "suggestion", one, mcSuggestionShape)
	if one["id"] != sid || dig(one, "draft", "name") != "Proj "+obj1 {
		t.Fatalf("GET suggestion %v", one)
	}
	assertShape(t, "unknown suggestion", c.get("/api/project-suggestions/"+esc(mcToken("nope"))).Want(404).Obj(), obj{"error": "not found"})

	// route: POST /api/project-suggestions/:id/revise
	for _, bad := range []any{map[string]any{}, map[string]any{"feedback": "   "}, map[string]any{"feedback": 3}} {
		assertShape(t, "revise without feedback", c.post("/api/project-suggestions/"+esc(sid)+"/revise", bad).Want(400).Obj(), obj{"error": "feedback is required"})
	}
	mark = ws.mark()
	rev := c.post("/api/project-suggestions/"+esc(sid)+"/revise", map[string]any{"feedback": "  the focus is wrong  "}).Want(200).Obj()
	assertShape(t, "revised", rev, mcSuggestionShape)
	assertShape(t, "revised values", rev, obj{
		"id": sid, "status": "open", "reason": "user said so",
		"draft": obj{"name": "Renamed " + obj1, "brief": "Better brief", "focus": "Later", "revisions": arr{obj{"feedback": "the focus is wrong"}}},
	})
	ws.waitFor(mark, 5*time.Second, "project_suggestion_updated (revise)", func(m map[string]any) bool {
		return m["type"] == "project_suggestion_updated" && dig(m, "data", "id") == sid && dig(m, "data", "draft", "name") == "Renamed "+obj1
	})
	if r := llm.RequestsOf(mockllm.KindChat); !strings.Contains(string(r[len(r)-1].Body), "the focus is wrong") {
		t.Fatalf("revise prompt lacks the feedback")
	}
	// The same answer again changes nothing — a failed redraft, 409.
	nochange := c.post("/api/project-suggestions/"+esc(sid)+"/revise", map[string]any{"feedback": "the focus is wrong"}).Want(409).Obj()
	assertShape(t, "unchanged revise", nochange, obj{"error": "could not revise this suggestion"})
	assertShape(t, "revise unknown", c.post("/api/project-suggestions/"+esc(mcToken("nope"))+"/revise", map[string]any{"feedback": "x"}).Want(409).Obj(), obj{"error": "could not revise this suggestion"})
	if got := c.get("/api/project-suggestions/" + esc(sid)).Want(200).Obj(); len(dig(got, "draft", "revisions").([]any)) != 1 {
		t.Fatalf("revisions after a 409 revise: %v", dig(got, "draft", "revisions"))
	}

	// route: POST /api/project-suggestions/:id/dismiss
	assertShape(t, "dismiss unknown", c.post("/api/project-suggestions/"+esc(mcToken("nope"))+"/dismiss", nil).Want(404).Obj(), obj{"error": "not found"})
	mark = ws.mark()
	dis := c.post("/api/project-suggestions/"+esc(sid)+"/dismiss", nil).Want(200).Obj()
	assertShape(t, "dismissed", dis, mcSuggestionShape)
	assertShape(t, "dismissed values", dis, obj{"id": sid, "status": "dismissed"})
	ws.waitFor(mark, 5*time.Second, "project_suggestion_updated (dismiss)", func(m map[string]any) bool {
		return m["type"] == "project_suggestion_updated" && dig(m, "data", "id") == sid && dig(m, "data", "status") == "dismissed"
	})
	if mcSuggestionIn(c.get("/api/project-suggestions").Want(200).Obj()["suggestions"], sid) {
		t.Fatal("dismissed suggestion still listed as open")
	}
	assertShape(t, "dismissed by id", c.get("/api/project-suggestions/"+esc(sid)).Want(200).Obj(), obj{"status": "dismissed"})
	// Only an open draft can be revised.
	c.post("/api/project-suggestions/"+esc(sid)+"/revise", map[string]any{"feedback": "rename it please"}).Want(409)

	// route: POST /api/project-suggestions/:id/accept
	c.post("/api/project-suggestions/"+esc(mcToken("nope"))+"/accept", map[string]any{}).Want(409)
	// No live thread among the given ids → 409.
	assertShape(t, "accept without threads", c.post("/api/project-suggestions/"+esc(sid)+"/accept", map[string]any{"threadIds": []any{mcToken("gone")}}).Want(409).Obj(),
		obj{"error": "could not accept this suggestion"})

	location := filepath.Join(t.TempDir(), "proj "+obj1)
	mark = ws.mark()
	// Accept works on a dismissed draft (only an accepted one is refused).
	acc := c.post("/api/project-suggestions/"+esc(sid)+"/accept", map[string]any{
		"name": "Final " + obj1, "location": location, "brief": "Final brief", "focus": "Final focus", "threadIds": []any{tids[0]},
	}).Want(200).Obj()
	assertShape(t, "accept", acc, obj{"workspaceId": "string", "linkedThreadIds": arr{"string"}})
	wsID := str(acc["workspaceId"])
	t.Cleanup(func() {
		for _, tid := range tids {
			c.del("/api/threads/" + esc(tid))
		}
		c.del("/api/workspaces/" + esc(wsID))
	})
	if l := acc["linkedThreadIds"].([]any); len(l) != 1 || l[0] != tids[0] {
		t.Fatalf("linkedThreadIds %v", l)
	}
	if st, err := os.Stat(location); err != nil || !st.IsDir() {
		t.Fatalf("accept did not create the project folder %s: %v", location, err)
	}
	ws.waitFor(mark, 5*time.Second, "project_suggestion_updated (accept)", func(m map[string]any) bool {
		return m["type"] == "project_suggestion_updated" && dig(m, "data", "id") == sid && dig(m, "data", "status") == "accepted" && dig(m, "data", "workspaceId") == wsID
	})
	ws.waitFor(mark, 5*time.Second, "thread_updated (linked)", func(m map[string]any) bool {
		return threadEvent("thread_updated", tids[0])(m) && dig(m, "data", "workspaceId") == wsID
	})
	ws.waitFor(mark, 5*time.Second, "workspaces_updated", isType("workspaces_updated"))

	if got := c.get("/api/threads/" + esc(tids[0])).Want(200).Obj(); got["workspaceId"] != wsID {
		t.Fatalf("linked thread workspaceId %v, want %s", got["workspaceId"], wsID)
	}
	if got := c.get("/api/threads/" + esc(tids[1])).Want(200).Obj(); got["workspaceId"] == wsID {
		t.Fatal("thread left out of threadIds was linked too")
	}
	var wsRow map[string]any
	for _, w := range c.get("/api/workspaces").Want(200).Arr() {
		if dig(w, "id") == wsID {
			wsRow = w.(map[string]any)
		}
	}
	if wsRow == nil || wsRow["name"] != "Final "+obj1 || wsRow["path"] != location {
		t.Fatalf("accepted workspace %v", wsRow)
	}
	if card := mcJSON(wsRow["projectCard"]); !strings.Contains(card, "Final brief") || !strings.Contains(card, "confirmedAt") {
		t.Fatalf("projectCard %s", card)
	}
	assertShape(t, "accepted by id", c.get("/api/project-suggestions/"+esc(sid)).Want(200).Obj(), obj{"status": "accepted", "workspaceId": wsID})

	// Accepting twice → 409.
	c.post("/api/project-suggestions/"+esc(sid)+"/accept", map[string]any{}).Want(409)
	// Dismissing an accepted suggestion → 409, and it stays accepted.
	assertShape(t, "dismiss accepted", c.post("/api/project-suggestions/"+esc(sid)+"/dismiss", nil).Want(409).Obj(), obj{"error": "suggestion already accepted"})
	assertShape(t, "still accepted", c.get("/api/project-suggestions/"+esc(sid)).Want(200).Obj(), obj{"status": "accepted", "workspaceId": wsID})
}
