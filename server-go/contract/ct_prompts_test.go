//go:build contract

package contract

import (
	"testing"
)

// promptShape is a quick prompt as the server returns it.
var promptShape = obj{
	"id": "string", "name": "string", "content": "string", "sortOrder": "number",
	"createdAt": "string", "updatedAt": "string",
}

// ctPrompt creates a quick prompt and deletes it when the test ends.
func ctPrompt(t *testing.T, c *ctClient, name, content string) map[string]any {
	t.Helper()
	p := c.post("/api/prompts", map[string]any{"name": name, "content": content}).Want(201).Obj()
	id := str(p["id"])
	t.Cleanup(func() { c.del("/api/prompts/" + esc(id)) })
	return p
}

func TestCtPromptsCRUD(t *testing.T) {
	c := newClient(t)
	name := uniq("ctprompt")

	// route: POST /api/prompts
	p := ctPrompt(t, c, name, "Say hello to {{who}}")
	assertShape(t, "POST /api/prompts", p, promptShape)
	if p["name"] != name || p["content"] != "Say hello to {{who}}" {
		t.Fatalf("created prompt: %v", p)
	}
	id := str(p["id"])

	// route: GET /api/prompts
	list := c.get("/api/prompts").Want(200).Arr()
	assertShape(t, "GET /api/prompts", list, arr{promptShape})
	found := false
	for _, x := range list {
		if dig(x, "id") == id {
			found = true
		}
	}
	if !found {
		t.Fatalf("GET /api/prompts lacks %s", id)
	}

	// route: GET /api/prompts/:id
	got := c.get("/api/prompts/" + esc(id)).Want(200).Obj()
	assertShape(t, "GET /api/prompts/:id", got, promptShape)
	if got["name"] != name {
		t.Fatalf("GET prompt: %v", got)
	}

	// route: PUT /api/prompts/:id
	upd := c.put("/api/prompts/"+esc(id), map[string]any{"content": "changed"}).Want(200).Obj()
	assertShape(t, "PUT /api/prompts/:id", upd, promptShape)
	if upd["content"] != "changed" || upd["name"] != name {
		t.Fatalf("PUT prompt: %v", upd)
	}
	if c.get("/api/prompts/"+esc(id)).Want(200).Obj()["content"] != "changed" {
		t.Fatalf("PUT did not persist")
	}
	newName := uniq("ctprompt-renamed")
	if c.put("/api/prompts/"+esc(id), map[string]any{"name": newName}).Want(200).Obj()["name"] != newName {
		t.Fatalf("rename did not apply")
	}
	// Renaming to its own name is not a duplicate.
	c.put("/api/prompts/"+esc(id), map[string]any{"name": newName}).Want(200)

	// route: DELETE /api/prompts/:id
	r := c.del("/api/prompts/" + esc(id)).Want(204)
	if len(r.Body) != 0 {
		t.Fatalf("DELETE body: %q", r.Body)
	}
	c.get("/api/prompts/" + esc(id)).Want(404)
	c.del("/api/prompts/" + esc(id)).Want(404)
}

func TestCtPromptsValidation(t *testing.T) {
	c := newClient(t)
	// route: POST /api/prompts
	for _, body := range []map[string]any{{}, {"name": "x"}, {"content": "y"}, {"name": "", "content": "y"}} {
		r := c.post("/api/prompts", body).Want(400).Obj()
		if r["error"] != "Missing required fields: name and content" {
			t.Fatalf("POST %v: %v", body, r)
		}
	}
	name := uniq("ctprompt")
	a := ctPrompt(t, c, name, "a")
	dup := c.post("/api/prompts", map[string]any{"name": name, "content": "b"}).Want(400).Obj()
	if dup["error"] != "A prompt with this name already exists" {
		t.Fatalf("duplicate POST: %v", dup)
	}

	// route: PUT /api/prompts/:id
	b := ctPrompt(t, c, uniq("ctprompt"), "b")
	r := c.put("/api/prompts/"+esc(str(b["id"])), map[string]any{"name": name}).Want(400).Obj()
	if r["error"] != "A prompt with this name already exists" {
		t.Fatalf("rename onto existing: %v", r)
	}
	_ = a
	missing := uniq("nope")
	if c.put("/api/prompts/"+missing, map[string]any{"content": "x"}).Want(404).Obj()["error"] != "Prompt not found" {
		t.Fatalf("PUT unknown id")
	}

	// route: GET /api/prompts/:id
	if c.get("/api/prompts/"+missing).Want(404).Obj()["error"] != "Prompt not found" {
		t.Fatalf("GET unknown id")
	}
	// route: DELETE /api/prompts/:id
	if c.del("/api/prompts/"+missing).Want(404).Obj()["error"] != "Prompt not found" {
		t.Fatalf("DELETE unknown id")
	}
}

func TestCtPromptsReorder(t *testing.T) {
	c := newClient(t)
	a := ctPrompt(t, c, uniq("ctprompt-a"), "a")
	b := ctPrompt(t, c, uniq("ctprompt-b"), "b")
	ida, idb := str(a["id"]), str(b["id"])
	if a["sortOrder"].(float64) >= b["sortOrder"].(float64) {
		t.Fatalf("new prompts append: a.sortOrder=%v b.sortOrder=%v", a["sortOrder"], b["sortOrder"])
	}

	// route: PUT /api/prompts/reorder
	r := c.put("/api/prompts/reorder", map[string]any{"orderedIds": []string{idb, ida}}).Want(200).Obj()
	assertShape(t, "PUT /api/prompts/reorder", r, obj{"success": true})
	if dig(c.get("/api/prompts/"+esc(idb)).Want(200).Obj(), "sortOrder") != 0.0 ||
		dig(c.get("/api/prompts/"+esc(ida)).Want(200).Obj(), "sortOrder") != 1.0 {
		t.Fatalf("reorder did not set sortOrder by position")
	}
	// GET /api/prompts lists by sortOrder: b before a.
	pos := map[string]int{}
	for i, x := range c.get("/api/prompts").Want(200).Arr() {
		pos[str(dig(x, "id"))] = i
	}
	if pos[idb] > pos[ida] {
		t.Fatalf("list order after reorder: b at %d, a at %d", pos[idb], pos[ida])
	}
	// Unknown ids are ignored.
	c.put("/api/prompts/reorder", map[string]any{"orderedIds": []string{uniq("nope")}}).Want(200)

	for _, body := range []any{map[string]any{}, map[string]any{"orderedIds": "x"}} {
		if c.put("/api/prompts/reorder", body).Want(400).Obj()["error"] != "orderedIds must be an array" {
			t.Fatalf("reorder %v", body)
		}
	}
}
