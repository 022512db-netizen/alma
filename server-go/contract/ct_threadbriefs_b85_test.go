//go:build contract

package contract

import (
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// B85: the brief pipeline's project line for an existing project. A thread
// whose brief shares an object with a project's card is put to the clerk;
// "belongs" proposes the link, anything else is recorded as answered.
func TestProjectSuggestionsLink(t *testing.T) {
	c := newClient(t)
	llm := mcBriefPipeline(t, c)
	c.put("/api/thread-briefs/config", map[string]any{"autoTodo": false}).Want(200)

	obj1 := mcToken("ctlink")
	w := ctWorkspace(t, c, ctTempDir(t))
	wid, wname := str(w["id"]), str(w["name"])
	c.put("/api/workspaces/"+esc(wid)+"/project-card", map[string]any{
		"brief": "Everything about " + obj1, "focus": "The " + obj1 + " port", "resume": []any{},
	}).Want(200)

	var tids []string
	for _, title := range []string{"yes", "no"} {
		tid := mcToken("ctlk")
		tids = append(tids, tid)
		mcImportThread(t, c, map[string]any{
			"id": tid, "title": "link " + title + " " + obj1,
			"messages": mcConversation(tid+"m", "Link "+title+" about "+obj1, "Done."),
		})
		llm.On(mcBodyHas(mcBriefSystemMarker, "USER: Link "+title+" about "+obj1), mockllm.Reply{Text: mcJSON(map[string]any{
			"topic": "Topic " + title, "goal": "g", "objects": []any{obj1}, "conclusions": []any{"c " + title}, "followUp": nil,
		})})
	}
	const linkMarker = "is this conversation part of that project"
	llm.On(mcBodyHas(linkMarker, "Topic yes"), mockllm.Reply{Text: mcJSON(map[string]any{"belongs": true, "reason": " Same " + obj1 + " work "})})
	llm.On(mcBodyHas(linkMarker, "Topic no"), mockllm.Reply{Text: mcJSON(map[string]any{"belongs": false, "reason": "only words"})})

	ws := wsDial(t, "/ws/threads")
	mark := ws.mark()
	c.post("/api/thread-briefs/backfill", map[string]any{"threadIds": []any{tids[0]}}).Want(200)
	ev := ws.waitFor(mark, 30*time.Second, "project_suggestion (link)", func(m map[string]any) bool {
		return m["type"] == "project_suggestion" && dig(m, "data", "workspaceId") == wid
	})
	sug := ev["data"].(map[string]any)
	assertShape(t, "link suggestion", sug, mcSuggestionShape)
	assertShape(t, "link suggestion values", sug, obj{
		"kind": "link", "workspaceId": wid, "threadIds": arr{tids[0]}, "status": "open", "reason": "Same " + obj1 + " work",
		"draft": obj{
			"name": wname, "brief": "Everything about " + obj1, "focus": "The " + obj1 + " port", "workspaceName": wname,
			"threads":     arr{obj{"id": tids[0], "title": "link yes " + obj1, "topic": "Topic yes"}},
			"conclusions": arr{"c yes"},
		},
	})
	var linkReq *mockllm.Request
	for _, q := range llm.RequestsOf(mockllm.KindChat) {
		if mcBodyHas(linkMarker, "Topic yes")(&q) {
			q := q
			linkReq = &q
		}
	}
	if linkReq == nil || !strings.Contains(string(linkReq.Body), "### Project: "+wname) || !strings.Contains(string(linkReq.Body), "Currently: The "+obj1+" port") {
		t.Fatalf("link prompt %v", linkReq)
	}

	// The second thread is answered "no": recorded, never listed, never re-asked.
	c.post("/api/thread-briefs/backfill", map[string]any{"threadIds": []any{tids[1]}}).Want(200)
	if _, ok := llm.WaitFor(30*time.Second, mcBodyHas(linkMarker, "Topic no")); !ok {
		t.Fatal("the second thread never reached the link clerk")
	}
	time.Sleep(700 * time.Millisecond)
	for _, s := range c.get("/api/project-suggestions").Want(200).Obj()["suggestions"].([]any) {
		if strings.Contains(mcJSON(dig(s, "threadIds")), tids[1]) {
			t.Fatalf("a rejected link is listed: %v", s)
		}
	}
	asked := func() int {
		n := 0
		for _, q := range llm.RequestsOf(mockllm.KindChat) {
			if mcBodyHas(linkMarker, "Topic no")(&q) {
				n++
			}
		}
		return n
	}
	before := asked()
	// New material re-briefs the thread; the same answered evidence is not asked again.
	c.del("/api/threads/" + esc(tids[1]))
	mcImportThread(t, c, map[string]any{
		"id": tids[1], "title": "link no " + obj1,
		"messages": mcConversation(tids[1]+"m", "Link no about "+obj1, "Done.", strings.Repeat("more ", 120)),
	})
	mark = ws.mark()
	c.post("/api/thread-briefs/backfill", map[string]any{"threadIds": []any{tids[1]}}).Want(200)
	ws.waitFor(mark, 30*time.Second, "re-brief", func(m map[string]any) bool {
		return m["type"] == "thread_brief_updated" && dig(m, "data", "threadId") == tids[1]
	})
	time.Sleep(700 * time.Millisecond)
	if asked() != before {
		t.Fatal("answered link evidence was asked again")
	}
}
