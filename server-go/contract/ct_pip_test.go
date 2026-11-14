//go:build contract

package contract

import (
	"strings"
	"testing"
	"time"
)

var pipStateShape = obj{"open": "bool", "activeItemId": "string|null", "items": arr{}, "bounds": "object|null"}

// pipItem returns the item with id from GET /api/pip/state, or nil.
func pipItem(c *ctClient, id string) map[string]any {
	for _, it := range c.get("/api/pip/state").Want(200).Obj()["items"].([]any) {
		if m, _ := it.(map[string]any); m["id"] == id {
			return m
		}
	}
	return nil
}

// ctPipReset clears the stack now and when the test ends (the PIP stack is
// process-global).
func ctPipReset(t *testing.T, c *ctClient) {
	t.Helper()
	c.post("/api/pip/hide", map[string]any{}).Want(200)
	t.Cleanup(func() { c.post("/api/pip/hide", map[string]any{}) })
}

func TestPipPresentStateInvalidateHide(t *testing.T) {
	c := newClient(t)
	ctPipReset(t, c)

	// route: GET /api/pip/state
	st := c.get("/api/pip/state").Want(200).Obj()
	assertShape(t, "pip state", st, pipStateShape)
	if st["open"] != false || len(st["items"].([]any)) != 0 || st["activeItemId"] != nil {
		t.Errorf("state after hide = %v, want closed and empty", st)
	}

	// route: POST /api/pip/present
	for _, body := range []map[string]any{{}, {"id": "x"}, {"id": "x", "kind": "tab"}, {"kind": "browser"}} {
		r := c.post("/api/pip/present", body).Want(400)
		if got := str(r.Obj()["error"]); got != `id and kind ("browser" | "computer") are required` {
			t.Errorf("present %v error = %q", body, got)
		}
	}

	tid := uniq("ct-pip-thread")
	bid := uniq("ct-pip-browser")
	r := c.post("/api/pip/present", map[string]any{"id": bid, "kind": "browser", "threadId": tid, "workspace": "ct-ws"})
	// NODE-BUG: headless (no Electron screen) showing the panel throws after
	// the item is stored, so present answers 500 but the item is in the
	// stack. With a display it answers {ok:true, activeItemId, items}.
	if r.Status == 200 {
		assertShape(t, "present", r.Obj(), obj{"ok": true, "activeItemId": "string|null", "items": arr{}})
	} else {
		r.Want(500)
		assertShape(t, "present error", r.Obj(), obj{"error": "string"})
	}
	it := pipItem(c, bid)
	if it == nil {
		t.Fatalf("presented item %s not in state", bid)
	}
	assertShape(t, "pip item", it, obj{"id": bid, "kind": "browser", "label": "Browser", "threadId": tid, "workspace": "ct-ws", "createdAt": "number", "updatedAt": "number"})
	if a := c.get("/api/pip/state").Want(200).Obj()["activeItemId"]; a != bid {
		t.Errorf("activeItemId = %v, want the new item %s", a, bid)
	}

	cid := uniq("ct-pip-computer")
	c.post("/api/pip/present", map[string]any{"id": cid, "kind": "computer"}).Want(200, 500)
	if it := pipItem(c, cid); it == nil || it["label"] != "Screen" || it["kind"] != "computer" {
		t.Errorf("computer item = %v, want label Screen", it)
	}
	// Re-presenting updates in place (label, updatedAt), keeping createdAt.
	c.post("/api/pip/present", map[string]any{"id": bid, "kind": "browser", "label": "Docs"}).Want(200, 500)
	it2 := pipItem(c, bid)
	if it2["label"] != "Docs" || it2["createdAt"] != it["createdAt"] || it2["threadId"] != tid {
		t.Errorf("re-present = %v, want label Docs, same createdAt and threadId", it2)
	}
	items := c.get("/api/pip/state").Want(200).Obj()["items"].([]any)
	if len(items) != 2 || dig(items, 0, "id") != bid {
		t.Errorf("items %v, want 2 sorted by createdAt", items)
	}

	// route: GET /api/pip/frame
	fr := c.get("/api/pip/frame?item=" + esc(uniq("nope"))).Want(200).Obj()
	if fr["success"] != false || fr["error"] != "No such PIP item" {
		t.Errorf("frame unknown item = %v", fr)
	}
	fr = c.get("/api/pip/frame?item=" + esc(bid)).Want(200).Obj()
	if fr["success"] != false || !strings.Contains(str(fr["error"]), "No in-app browser") {
		t.Errorf("frame browser item without a browser = %v", fr)
	}
	// (frame for a computer item would capture the real screen — not called.)

	// route: POST /api/pip/invalidate
	r = c.post("/api/pip/invalidate", map[string]any{}).Want(400)
	if got := str(r.Obj()["error"]); got != "id or threadId is required" {
		t.Errorf("invalidate error = %q", got)
	}
	inv := c.post("/api/pip/invalidate", map[string]any{"threadId": tid}).Want(200).Obj()
	assertShape(t, "invalidate", inv, obj{"ok": true, "items": arr{}})
	// Retired after the completion effect (420 ms).
	eventually(t, 5*time.Second, "thread's item retired", func() bool { return pipItem(c, bid) == nil })
	if pipItem(c, cid) == nil {
		t.Errorf("invalidating a thread dropped another thread's item")
	}
	// Unknown id: no-op.
	c.post("/api/pip/invalidate", map[string]any{"id": uniq("nope")}).Want(200)
	c.post("/api/pip/invalidate", map[string]any{"id": cid}).Want(200)
	eventually(t, 5*time.Second, "last item retired", func() bool {
		s := c.get("/api/pip/state").Want(200).Obj()
		return len(s["items"].([]any)) == 0 && s["open"] == false && s["activeItemId"] == nil
	})

	// route: POST /api/pip/hide
	c.post("/api/pip/present", map[string]any{"id": bid, "kind": "browser"}).Want(200, 500)
	h := c.post("/api/pip/hide", map[string]any{}).Want(200).Obj()
	assertShape(t, "hide", h, obj{"ok": true, "open": false})
	if s := c.get("/api/pip/state").Want(200).Obj(); len(s["items"].([]any)) != 0 {
		t.Errorf("items after hide = %v", s["items"])
	}
}

func TestPipMove(t *testing.T) {
	c := newClient(t)
	// route: POST /api/pip/move
	for _, body := range []map[string]any{{}, {"x": 1}, {"x": "1", "y": 2}} {
		r := c.post("/api/pip/move", body).Want(400)
		if got := str(r.Obj()["error"]); got != "x and y (numbers) are required" {
			t.Errorf("move %v error = %q", body, got)
		}
	}
	ctPipReset(t, c)
	// No panel open: nothing moves.
	mv := c.post("/api/pip/move", map[string]any{"x": 10, "y": 20}).Want(200).Obj()
	assertShape(t, "move", mv, obj{"moved": false, "bounds": "null"})
}

// Computer-Use activity raises the shared "computer" item, labelled after
// the driven app; the target is remembered for later calls that name none.
func TestPipComputerUseActivity(t *testing.T) {
	c := newClient(t)
	ctPipReset(t, c)

	leaf := uniq("ct-app")
	want := strings.ToUpper(leaf[:1]) + strings.ReplaceAll(leaf[1:], "-", " ")

	// route: POST /api/pip/computer-use-activity
	r := c.post("/api/pip/computer-use-activity", map[string]any{"bundle": "com.ct." + leaf, "pid": 4242}).Want(200).Obj()
	assertShape(t, "activity", r, obj{"ok": true})
	var item map[string]any
	for _, it := range c.get("/api/pip/state").Want(200).Obj()["items"].([]any) {
		if m, _ := it.(map[string]any); m["kind"] == "computer" {
			item = m
		}
	}
	if item == nil {
		t.Fatalf("no computer item after activity")
	}
	assertShape(t, "computer item", item, obj{"id": "string", "kind": "computer", "label": want, "targetBundle": "com.ct." + leaf, "targetPid": 4242.0})
	id := str(item["id"])

	// Hidden, then activity without a target: the last app is still the scope.
	c.post("/api/pip/hide", map[string]any{}).Want(200)
	c.post("/api/pip/computer-use-activity", map[string]any{}).Want(200)
	it := pipItem(c, id)
	if it == nil || it["label"] != want || it["targetBundle"] != "com.ct."+leaf {
		t.Errorf("item after target-less activity = %v, want the remembered app", it)
	}

	// Switched off in settings: activity raises nothing.
	c.post("/api/pip/hide", map[string]any{}).Want(200)
	ctPatchSettingsReset(t, c, map[string]any{"computerUsePipEnabled": false}, map[string]any{"computerUsePipEnabled": true})
	c.post("/api/pip/computer-use-activity", map[string]any{"bundle": "com.ct.other"}).Want(200)
	if it := pipItem(c, id); it != nil {
		t.Errorf("item raised with computerUsePipEnabled=false: %v", it)
	}
}
