//go:build contract

package contract

import (
	"testing"
	"time"
)

var pbLabelShape = obj{"id": "string", "name": "string", "color": "string", "sortOrder": "number", "createdAt": "string", "updatedAt": "string"}

func pbLabel(t *testing.T, c *ctClient, name, color string) map[string]any {
	t.Helper()
	l := c.post("/api/thread-labels", map[string]any{"name": name, "color": color}).Want(201).Obj()
	id := str(l["id"])
	t.Cleanup(func() { c.del("/api/thread-labels/" + esc(id)) })
	return l
}

func pbLabelIndex(list []any, id string) int {
	for i, x := range list {
		if dig(x, "id") == id {
			return i
		}
	}
	return -1
}

func TestThreadLabelsCRUD(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/settings")
	labelsUpdated := func(m map[string]any) bool { return m["type"] == "labels_updated" }

	// route: POST /api/thread-labels
	assertShape(t, "missing color", c.post("/api/thread-labels", map[string]any{"name": "x"}).Want(400).Obj(),
		obj{"error": "Missing required fields: name and color"})
	c.post("/api/thread-labels", map[string]any{"color": "#fff"}).Want(400)
	// route: WS /ws/settings
	mark := ws.mark()
	name := uniq("ct label")
	l := pbLabel(t, c, name, "#ff0000")
	assertShape(t, "created label", l, pbLabelShape)
	if l["name"] != name || l["color"] != "#ff0000" || l["createdAt"] != l["updatedAt"] {
		t.Fatalf("created label: %v", l)
	}
	ev := ws.waitFor(mark, 5*time.Second, "labels_updated (create)", labelsUpdated)
	assertShape(t, "labels_updated", ev, obj{"type": "labels_updated", "data": "null", "timestamp": "string"})
	id := str(l["id"])

	// New labels go to the end.
	l2 := pbLabel(t, c, uniq("ct label"), "#00ff00")
	if l2["sortOrder"].(float64) <= l["sortOrder"].(float64) {
		t.Fatalf("second label sortOrder %v <= first %v", l2["sortOrder"], l["sortOrder"])
	}

	// route: GET /api/thread-labels/:id
	assertShape(t, "get label", c.get("/api/thread-labels/"+esc(id)).Want(200).Obj(), obj{"id": id, "name": name, "color": "#ff0000"})
	assertShape(t, "missing label", c.get("/api/thread-labels/ct-no-such-label").Want(404).Obj(), obj{"error": "Thread label not found"})

	// route: GET /api/thread-labels
	list := c.get("/api/thread-labels").Want(200).Arr()
	assertShape(t, "labels", list, arr{pbLabelShape})
	if i, j := pbLabelIndex(list, id), pbLabelIndex(list, str(l2["id"])); i < 0 || j < 0 || i > j {
		t.Fatalf("label order %d, %d", i, j)
	}

	// route: PUT /api/thread-labels/:id
	time.Sleep(5 * time.Millisecond)
	mark = ws.mark()
	up := c.put("/api/thread-labels/"+esc(id), map[string]any{"name": "CT renamed", "color": "#0000ff"}).Want(200).Obj()
	assertShape(t, "updated label", up, obj{"id": id, "name": "CT renamed", "color": "#0000ff", "sortOrder": l["sortOrder"], "createdAt": l["createdAt"]})
	if up["updatedAt"] == l["updatedAt"] {
		t.Fatalf("updatedAt did not change: %v", up)
	}
	ws.waitFor(mark, 5*time.Second, "labels_updated (update)", labelsUpdated)
	// A partial update keeps the other fields.
	up = c.put("/api/thread-labels/"+esc(id), map[string]any{"color": "#123456"}).Want(200).Obj()
	assertShape(t, "partial update", up, obj{"name": "CT renamed", "color": "#123456"})
	assertShape(t, "persisted", c.get("/api/thread-labels/"+esc(id)).Want(200).Obj(), obj{"name": "CT renamed", "color": "#123456"})
	assertShape(t, "update missing", c.put("/api/thread-labels/ct-no-such-label", map[string]any{"name": "x"}).Want(404).Obj(),
		obj{"error": "Thread label not found"})

	// route: DELETE /api/thread-labels/:id
	mark = ws.mark()
	r := c.del("/api/thread-labels/" + esc(id)).Want(204)
	if len(r.Body) != 0 {
		t.Fatalf("DELETE body: %q", r.Body)
	}
	ws.waitFor(mark, 5*time.Second, "labels_updated (delete)", labelsUpdated)
	c.get("/api/thread-labels/" + esc(id)).Want(404)
	assertShape(t, "delete missing", c.del("/api/thread-labels/"+esc(id)).Want(404).Obj(), obj{"error": "Thread label not found"})
	if pbLabelIndex(c.get("/api/thread-labels").Want(200).Arr(), id) >= 0 {
		t.Fatalf("deleted label still listed")
	}
}

func TestThreadLabelsReorder(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/settings")
	a := pbLabel(t, c, uniq("ct a"), "#111111")
	b := pbLabel(t, c, uniq("ct b"), "#222222")
	aid, bid := str(a["id"]), str(b["id"])

	// route: PUT /api/thread-labels/reorder
	assertShape(t, "not an array", c.put("/api/thread-labels/reorder", map[string]any{"orderedIds": "x"}).Want(400).Obj(),
		obj{"error": "orderedIds must be an array"})
	c.put("/api/thread-labels/reorder", map[string]any{}).Want(400)

	// route: WS /ws/settings
	mark := ws.mark()
	// Unknown ids are ignored; sortOrder = index in orderedIds.
	ok := c.put("/api/thread-labels/reorder", map[string]any{"orderedIds": []string{bid, "ct-no-such-label", aid}}).Want(200).Obj()
	assertShape(t, "reorder", ok, obj{"success": true})
	ws.waitFor(mark, 5*time.Second, "labels_updated (reorder)", func(m map[string]any) bool { return m["type"] == "labels_updated" })

	assertShape(t, "b", c.get("/api/thread-labels/"+esc(bid)).Want(200).Obj(), obj{"sortOrder": 0.0})
	assertShape(t, "a", c.get("/api/thread-labels/"+esc(aid)).Want(200).Obj(), obj{"sortOrder": 2.0})
	list := c.get("/api/thread-labels").Want(200).Arr()
	if i, j := pbLabelIndex(list, bid), pbLabelIndex(list, aid); i < 0 || j < 0 || i > j {
		t.Fatalf("after reorder b at %d, a at %d", i, j)
	}
}
