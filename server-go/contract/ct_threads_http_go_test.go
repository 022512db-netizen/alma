//go:build contract

package contract

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

// The thread/message HTTP routes the Go server owns (internal/threadshttp):
// row shapes and key order, list filters, the metadata merge and activePath
// guard of PUT, both paging modes of the messages list, and each write's
// /ws/threads broadcasts (type, payload, order). Every assertion holds
// against Node as well.

// ctThreadKeys is a chat_threads row as Drizzle returns it.
var ctThreadKeys = []string{"id", "title", "model", "tools", "toolsCompactView", "promptAppId", "workspaceId", "artifactWorkspaceId",
	"isGenerating", "isFavorited", "isFavoritePinned", "favoritePinnedOrder", "sidebarPinSlot", "isIncognito", "enableArtifacts",
	"parentThreadId", "reasoningEffort", "fastMode", "skillIds", "metadata", "createdAt", "updatedAt"}

var ctMessageKeys = []string{"id", "threadId", "parentId", "slotId", "depth", "parentToolCallId", "message", "timestamp", "metadata", "createdAt", "updatedAt"}

// thKeys returns the key order of a JSON object (raw, or the element at
// index of a JSON array when index >= 0).
func thKeys(t *testing.T, raw []byte, index int) []string {
	t.Helper()
	if index >= 0 {
		var arr []json.RawMessage
		if err := json.Unmarshal(raw, &arr); err != nil || index >= len(arr) {
			t.Fatalf("not an array with %d elements: %.200s", index+1, raw)
		}
		raw = arr[index]
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		t.Fatalf("not an object: %.200s", raw)
	}
	var keys []string
	for dec.More() {
		k, _ := dec.Token()
		keys = append(keys, k.(string))
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			t.Fatal(err)
		}
	}
	return keys
}

func thIDs(list []any) []string {
	var out []string
	for _, x := range list {
		out = append(out, str(dig(x, "id")))
	}
	return out
}

func TestCtThreadsHTTPCreate(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")

	// route: POST /api/threads
	wantErr(t, c.post("/api/threads", map[string]any{}), 400, "Title is required")
	wantErr(t, c.post("/api/threads", map[string]any{"title": ""}), 400, "Title is required")

	mark := ws.mark()
	r := c.post("/api/threads", map[string]any{"title": uniq("ct create"), "noProject": true, "workspaceId": "ct-no-such-ws", "reasoningEffort": "high"}).Want(201)
	th := r.Obj()
	tid := str(th["id"])
	t.Cleanup(func() { c.del("/api/threads/" + esc(tid)) })
	if k := thKeys(t, r.Body, -1); !reflect.DeepEqual(k, ctThreadKeys) {
		t.Fatalf("thread keys %v", k)
	}
	// A vanished workspace counts as none; a known effort is kept.
	assertShape(t, "created", th, obj{"workspaceId": "null", "model": "null", "reasoningEffort": "high", "isGenerating": false,
		"enableArtifacts": false, "metadata": obj{}, "sidebarPinSlot": "null", "tools": "null", "createdAt": "string"})
	if len(th["metadata"].(map[string]any)) != 0 {
		t.Fatalf("metadata %v", th["metadata"])
	}
	// route: WS /ws/threads
	ev := ws.waitFor(mark, 5*time.Second, "thread_created", threadEvent("thread_created", tid))
	if !reflect.DeepEqual(ev["data"], th) {
		t.Fatalf("thread_created data %v, response %v", ev["data"], th)
	}

	// An unknown effort leaves the column default; model is kept as given.
	th2 := ctThread(t, c, map[string]any{"noProject": true, "model": "ct:model", "reasoningEffort": "bogus"})
	assertShape(t, "bogus effort", th2, obj{"model": "ct:model", "reasoningEffort": "medium"})

	// A project's run defaults: its model when none is named, its effort always.
	w := ctWorkspace(t, c, ctTempDir(t))
	wid := str(w["id"])
	c.put("/api/workspaces/"+esc(wid)+"/project-config", map[string]any{"defaultModel": "  ct:proj  ", "defaultReasoningEffort": "low"}).Want(200)
	th3 := ctThread(t, c, map[string]any{"workspaceId": wid, "reasoningEffort": "high"})
	assertShape(t, "project defaults", th3, obj{"workspaceId": wid, "model": "ct:proj", "reasoningEffort": "low"})
	th4 := ctThread(t, c, map[string]any{"workspaceId": wid, "model": "ct:mine"})
	assertShape(t, "named model", th4, obj{"model": "ct:mine", "reasoningEffort": "low"})
}

func TestCtThreadsHTTPList(t *testing.T) {
	c := newClient(t)
	plain := ctThread(t, c, map[string]any{"noProject": true})
	pid := str(plain["id"])
	cron := str(ctThread(t, c, map[string]any{"title": "⏰ Cron: " + uniq("ct"), "noProject": true})["id"])
	cronMeta := str(ctThread(t, c, map[string]any{"noProject": true})["id"])
	team := str(ctThread(t, c, map[string]any{"noProject": true})["id"])
	c.put("/api/threads/"+esc(cronMeta), map[string]any{"metadata": map[string]any{"isCron": true}}).Want(200)
	c.put("/api/threads/"+esc(team), map[string]any{"metadata": map[string]any{"teamChannel": "ct"}}).Want(200)
	m1 := t2Inject(t, c, pid, "user", t2Text("hello"))
	c.put("/api/threads/"+esc(pid), map[string]any{"metadata": map[string]any{"activePath": []any{m1}, "savedTails": map[string]any{}, "ctKeep": 1.0}}).Want(200)

	// route: GET /api/threads
	for _, q := range []string{"", "?showExternal=true", "?fields=list"} {
		r := c.get("/api/threads" + q).Want(200)
		ids := thIDs(r.Arr())
		if !contains(ids, pid) || contains(ids, cron) || contains(ids, cronMeta) || contains(ids, team) {
			t.Fatalf("GET /api/threads%s: plain %v cron %v cronMeta %v team %v", q, contains(ids, pid), contains(ids, cron), contains(ids, cronMeta), contains(ids, team))
		}
		if k := thKeys(t, r.Body, 0); !reflect.DeepEqual(k, ctThreadKeys) {
			t.Fatalf("GET /api/threads%s keys %v", q, k)
		}
	}
	find := func(list []any) map[string]any {
		for _, x := range list {
			if str(dig(x, "id")) == pid {
				return x.(map[string]any)
			}
		}
		t.Fatalf("%s not listed", pid)
		return nil
	}
	full := find(c.get("/api/threads").Want(200).Arr())
	if ap, _ := dig(full, "metadata", "activePath").([]any); len(ap) != 1 || dig(full, "metadata", "savedTails") == nil {
		t.Fatalf("full row metadata %v", full["metadata"])
	}
	// fields=list leaves the per-message bookkeeping out of metadata.
	item := find(c.get("/api/threads?fields=list").Want(200).Arr())
	if im, _ := item["metadata"].(map[string]any); im == nil || im["ctKeep"] != 1.0 || im["activePath"] != nil || im["savedTails"] != nil {
		t.Fatalf("list item metadata %v", item["metadata"])
	}

	// ids: exactly those rows, no filter.
	ids := thIDs(c.get("/api/threads?ids=" + pid + ",," + cron + "," + team + ",ct-no-such-thread").Want(200).Arr())
	if len(ids) != 3 || !contains(ids, pid) || !contains(ids, cron) || !contains(ids, team) {
		t.Fatalf("ids = %v", ids)
	}
	if v := c.get("/api/threads?ids=,").Want(200).Arr(); len(v) != 0 {
		t.Fatalf("ids=, = %v", v)
	}
}

func TestCtThreadsHTTPUpdate(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")
	tid := str(ctThread(t, c, map[string]any{"noProject": true})["id"])
	m1 := t2Inject(t, c, tid, "user", t2Text("one"))
	m2 := t2Inject(t, c, tid, "assistant", t2Text("two"))

	// route: PUT /api/threads/:id
	wantErr(t, c.put("/api/threads/ct-no-such-thread", map[string]any{"title": "x"}), 404, "Thread not found")

	mark := ws.mark()
	r := c.put("/api/threads/"+esc(tid), map[string]any{
		"title": "ct renamed", "isFavorited": true, "sidebarPinSlot": 2,
		"metadata": map[string]any{"ctA": 1, "activePath": []any{m1, "ct-ghost", m2}},
	}).Want(200)
	u := r.Obj()
	if k := thKeys(t, r.Body, -1); !reflect.DeepEqual(k, ctThreadKeys) {
		t.Fatalf("keys %v", k)
	}
	// sidebarPinSlot has its own route; an activePath entry with no row is refused.
	assertShape(t, "updated", u, obj{"title": "ct renamed", "isFavorited": true, "sidebarPinSlot": "null"})
	if ap := t2Strs(dig(u, "metadata", "activePath").([]any)); !tfEq(ap, []string{m1, m2}) {
		t.Fatalf("activePath %v", ap)
	}
	ev := ws.waitFor(mark, 5*time.Second, "thread_updated", threadEvent("thread_updated", tid))
	if !reflect.DeepEqual(ev["data"], u) {
		t.Fatalf("thread_updated data %v, response %v", ev["data"], u)
	}

	// Metadata merges into what is stored; null merges nothing.
	u2 := c.put("/api/threads/"+esc(tid), map[string]any{"metadata": map[string]any{"ctB": "x"}}).Want(200).Obj()
	if dig(u2, "metadata", "ctA") != 1.0 || dig(u2, "metadata", "ctB") != "x" || len(dig(u2, "metadata", "activePath").([]any)) != 2 {
		t.Fatalf("merged metadata %v", u2["metadata"])
	}
	u3 := c.put("/api/threads/"+esc(tid), map[string]any{"metadata": nil, "skipUpdatedAt": true}).Want(200).Obj()
	if !reflect.DeepEqual(u3["metadata"], u2["metadata"]) || u3["updatedAt"] != u2["updatedAt"] {
		t.Fatalf("null metadata / skipUpdatedAt: %v %v vs %v", u3["metadata"], u3["updatedAt"], u2["updatedAt"])
	}
	time.Sleep(5 * time.Millisecond)
	u4 := c.put("/api/threads/"+esc(tid), map[string]any{"tools": []any{"a"}, "fastMode": true}).Want(200).Obj()
	if u4["updatedAt"] == u3["updatedAt"] || !reflect.DeepEqual(u4["tools"], []any{"a"}) || u4["fastMode"] != true {
		t.Fatalf("u4 %v", u4)
	}
}

func TestCtThreadsHTTPSidebarPinOrder(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")
	a := str(ctThread(t, c, nil)["id"])
	b := str(ctThread(t, c, nil)["id"])
	t.Cleanup(func() {
		c.put("/api/threads/"+esc(a)+"/sidebar-pin", map[string]any{"slot": nil})
		c.put("/api/threads/"+esc(b)+"/sidebar-pin", map[string]any{"slot": nil})
	})
	// route: PUT /api/threads/:id/sidebar-pin
	wantErr(t, c.put("/api/threads/"+esc(a)+"/sidebar-pin", map[string]any{"slot": 0}), 400, "slot must be null or an integer from 1 to 3")
	wantErr(t, c.put("/api/threads/ct-no-such-thread/sidebar-pin", map[string]any{"slot": 2}), 404, "Thread not found")
	pinMark := ws.mark()
	r := c.put("/api/threads/"+esc(a)+"/sidebar-pin", map[string]any{"slot": 2}).Want(200)
	// Let a's own pin broadcast land first, so a late copy of it is not
	// mistaken for the eviction below when the machine is loaded.
	ws.waitFor(pinMark, 5*time.Second, "thread_updated a", threadEvent("thread_updated", a))
	if k := thKeys(t, r.Body, -1); !reflect.DeepEqual(k, []string{"thread", "replacedThreadId"}) {
		t.Fatalf("keys %v", k)
	}
	// The evicted thread is broadcast before the one taking the slot.
	mark := ws.mark()
	c.put("/api/threads/"+esc(b)+"/sidebar-pin", map[string]any{"slot": 2}).Want(200)
	ws.waitFor(mark, 5*time.Second, "thread_updated b", threadEvent("thread_updated", b))
	var order []string
	for _, m := range ws.since(mark) {
		if m["type"] == "thread_updated" && (dig(m, "data", "id") == a || dig(m, "data", "id") == b) {
			order = append(order, str(dig(m, "data", "id")))
		}
	}
	if !tfEq(order, []string{a, b}) {
		t.Fatalf("broadcast order %v, want [%s %s]", order, a, b)
	}
}

func TestCtThreadsHTTPMessages(t *testing.T) {
	c := newClient(t)
	tid := str(ctThread(t, c, nil)["id"])
	var ids []string
	for i := 0; i < 3; i++ {
		ids = append(ids, t2Inject(t, c, tid, "user", t2Text("m")))
		time.Sleep(3 * time.Millisecond)
	}

	// route: GET /api/threads/:threadId/messages
	r := c.get("/api/threads/" + esc(tid) + "/messages").Want(200)
	if all := thIDs(r.Arr()); !tfEq(all, ids) {
		t.Fatalf("all %v want %v", all, ids)
	}
	if k := thKeys(t, r.Body, 0); !reflect.DeepEqual(k, ctMessageKeys) {
		t.Fatalf("message keys %v", k)
	}
	if v := c.get("/api/threads/ct-no-such-thread/messages").Want(200).Arr(); len(v) != 0 {
		t.Fatalf("unknown thread %v", v)
	}
	pageKeys := []string{"messages", "total", "scope", "missingMessageIds", "offset", "limit", "hasMore", "nextOffset"}
	wantErr(t, c.get("/api/threads/ct-no-such-thread/messages?page=1"), 404, "Thread not found")
	for _, q := range []string{"limit=0", "limit=101", "offset=-1", "limit=2.5", "limit=x"} {
		wantErr(t, c.get("/api/threads/"+esc(tid)+"/messages?page=1&"+q), 400, "limit must be 1–100 and offset a nonnegative integer")
	}

	// The active path: pages over its ids, reporting the ones with no row.
	c.put("/api/threads/"+esc(tid), map[string]any{"metadata": map[string]any{"activePath": ids}}).Want(200)
	r = c.get("/api/threads/" + esc(tid) + "/messages?page=1&limit=2").Want(200)
	if k := thKeys(t, r.Body, -1); !reflect.DeepEqual(k, pageKeys) {
		t.Fatalf("page keys %v", k)
	}
	p := r.Obj()
	assertShape(t, "page 1", p, obj{"total": 3.0, "scope": "active-path", "missingMessageIds": arr{}, "offset": 0.0, "limit": 2.0, "hasMore": true, "nextOffset": 2.0})
	if got := thIDs(p["messages"].([]any)); !tfEq(got, ids[:2]) {
		t.Fatalf("page 1 %v", got)
	}
	p = c.get("/api/threads/" + esc(tid) + "/messages?page=1&limit=2&offset=2").Want(200).Obj()
	assertShape(t, "page 2", p, obj{"total": 3.0, "hasMore": false, "nextOffset": "null"})
	if got := thIDs(p["messages"].([]any)); !tfEq(got, ids[2:]) {
		t.Fatalf("page 2 %v", got)
	}

	// route: GET /api/threads/:threadId/subagent-messages
	if v := c.get("/api/threads/" + esc(tid) + "/subagent-messages").Want(200).Arr(); len(v) != 0 {
		t.Fatalf("subagent messages %v", v)
	}
}

func TestCtThreadsHTTPDeleteMessage(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")
	tid := str(ctThread(t, c, nil)["id"])
	m1 := t2Inject(t, c, tid, "user", t2Text("keep"))
	m2 := t2Inject(t, c, tid, "user", t2Text("drop"))
	before := c.get("/api/threads?ids=" + tid).Want(200).Arr()[0].(map[string]any)["updatedAt"]
	time.Sleep(5 * time.Millisecond)

	// route: DELETE /api/messages/:messageId
	wantErr(t, c.del("/api/messages/ct-no-such-message"), 404, "Message not found")
	mark := ws.mark()
	r := c.del("/api/messages/" + esc(m2)).Want(204)
	if len(r.Body) != 0 {
		t.Fatalf("204 body %q", r.Body)
	}
	// message_deleted is what tombstones the id on every client.
	ev := ws.waitFor(mark, 5*time.Second, "message_deleted", isType("message_deleted"))
	if !reflect.DeepEqual(ev["data"], map[string]any{"id": m2, "threadId": tid}) {
		t.Fatalf("message_deleted data %v", ev["data"])
	}
	if all := tfAll(t, c, tid); !tfEq(all, []string{m1}) {
		t.Fatalf("rows after delete %v", all)
	}
	after := c.get("/api/threads?ids=" + tid).Want(200).Arr()[0].(map[string]any)["updatedAt"]
	if after == before {
		t.Fatalf("thread updatedAt not bumped")
	}
	wantErr(t, c.del("/api/messages/"+esc(m2)), 404, "Message not found")
}

func TestCtThreadsHTTPSwitchVersionEdges(t *testing.T) {
	c := newClient(t)
	tid := str(ctThread(t, c, nil)["id"])
	u := t2Inject(t, c, tid, "user", t2Text("q"))
	a := t2Inject(t, c, tid, "assistant", t2Text("a"))

	// route: POST /api/messages/:messageId/switch-version
	// A message alone in its slot cycles to itself.
	c.put("/api/threads/"+esc(tid), map[string]any{"metadata": map[string]any{"activePath": []any{u, a}}}).Want(200)
	v := c.post("/api/messages/"+esc(a)+"/switch-version", map[string]any{"direction": "next"}).Want(200)
	if k := thKeys(t, v.Body, -1); !reflect.DeepEqual(k, []string{"activePath"}) {
		t.Fatalf("keys %v", k)
	}
	if ap := t2Strs(v.Obj()["activePath"].([]any)); !tfEq(ap, []string{u, a}) {
		t.Fatalf("self switch %v", ap)
	}
	// The tail after the switched message is saved under its id.
	meta := c.get("/api/threads?ids=" + tid).Want(200).Arr()[0].(map[string]any)["metadata"]
	if st, _ := dig(meta, "savedTails", a).([]any); st == nil || len(st) != 0 {
		t.Fatalf("savedTails %v", dig(meta, "savedTails"))
	}
	wantErr(t, c.post("/api/messages/ct-no-such-message/switch-version", map[string]any{}), 404, "Message not found")
	if strings.Contains(string(v.Body), "error") {
		t.Fatalf("body %s", v.Body)
	}
}
