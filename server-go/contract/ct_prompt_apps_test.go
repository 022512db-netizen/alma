//go:build contract

package contract

import (
	"testing"
	"time"
)

var promptAppShape = obj{
	"id": "string", "name": "string", "description": "string|null", "icon": "string|null",
	"promptTemplate": "string", "placeholders": "array", "model": "string|null",
	"tools": "array|string|null", "reasoningEffort": "string|null",
	"expectsImageResult": "bool", "isIncognito": "bool", "enabled": "bool",
	"shortcut": "string|null", "windowWidth": "number|null", "windowHeight": "number|null",
	"fontSize": "number|null", "sortOrder": "number", "createdAt": "string", "updatedAt": "string",
}

var promptAppExecutionShape = obj{
	"id": "string", "promptAppId": "string", "threadId": "string|null", "inputValues": "object",
	"generatedPrompt": "string", "attachmentCount": "number", "createdAt": "string",
}

// ctPromptApp creates a prompt app (extra fields merged) and deletes it when
// the test ends.
func ctPromptApp(t *testing.T, c *ctClient, extra map[string]any) map[string]any {
	t.Helper()
	body := map[string]any{"name": uniq("ct app"), "promptTemplate": "Translate {{text}}"}
	for k, v := range extra {
		body[k] = v
	}
	a := c.post("/api/prompt-apps", body).Want(201).Obj()
	id := str(a["id"])
	t.Cleanup(func() { c.del("/api/prompt-apps/" + esc(id)) })
	return a
}

func TestCtPromptAppsCRUD(t *testing.T) {
	c := newClient(t)
	// route: POST /api/prompt-apps
	minimal := ctPromptApp(t, c, nil)
	assertShape(t, "POST /api/prompt-apps (minimal)", minimal, promptAppShape)
	// Defaults.
	assertShape(t, "prompt app defaults", minimal, obj{
		"description": "null", "icon": "null", "model": "null", "tools": "null", "reasoningEffort": "null",
		"expectsImageResult": false, "isIncognito": false, "enabled": true, "shortcut": "null",
	})
	if len(minimal["placeholders"].([]any)) != 0 {
		t.Fatalf("placeholders default: %v", minimal["placeholders"])
	}

	placeholders := []any{map[string]any{"key": "text", "label": "Text", "type": "text", "required": true}}
	full := ctPromptApp(t, c, map[string]any{
		"description": "d", "icon": "🌐", "placeholders": placeholders, "model": "p:m",
		"tools": []string{"bash"}, "reasoningEffort": "high", "expectsImageResult": true,
		"isIncognito": true, "enabled": false, "shortcut": "Cmd+Shift+9",
	})
	assertShape(t, "POST /api/prompt-apps (full)", full, promptAppShape)
	assertShape(t, "full prompt app", full, obj{
		"description": "d", "icon": "🌐", "model": "p:m", "tools": arr{"string"}, "reasoningEffort": "high",
		"expectsImageResult": true, "isIncognito": true, "enabled": false, "shortcut": "Cmd+Shift+9",
		"placeholders": arr{obj{"key": "text", "label": "Text", "type": "text", "required": true}},
	})
	if full["sortOrder"].(float64) <= minimal["sortOrder"].(float64) {
		t.Fatalf("new apps append: %v then %v", minimal["sortOrder"], full["sortOrder"])
	}
	auto := ctPromptApp(t, c, map[string]any{"tools": "__auto__"})
	if auto["tools"] != "__auto__" {
		t.Fatalf("tools __auto__: %v", auto["tools"])
	}
	id := str(full["id"])

	// route: GET /api/prompt-apps
	list := c.get("/api/prompt-apps").Want(200).Arr()
	assertShape(t, "GET /api/prompt-apps", list, arr{promptAppShape})
	ids := map[string]bool{}
	for _, x := range list {
		ids[str(dig(x, "id"))] = true
	}
	if !ids[id] || !ids[str(minimal["id"])] {
		t.Fatalf("GET /api/prompt-apps lacks the new apps")
	}

	// route: GET /api/prompt-apps/:id
	got := c.get("/api/prompt-apps/" + esc(id)).Want(200).Obj()
	assertShape(t, "GET /api/prompt-apps/:id", got, promptAppShape)
	if got["name"] != full["name"] || got["shortcut"] != "Cmd+Shift+9" {
		t.Fatalf("GET app: %v", got)
	}

	// route: PUT /api/prompt-apps/:id
	upd := c.put("/api/prompt-apps/"+esc(id), map[string]any{"name": "renamed", "enabled": true, "fontSize": 15}).Want(200).Obj()
	assertShape(t, "PUT /api/prompt-apps/:id", upd, promptAppShape)
	if upd["name"] != "renamed" || upd["enabled"] != true || upd["fontSize"] != 15.0 || upd["description"] != "d" {
		t.Fatalf("PUT app (partial update keeps other fields): %v", upd)
	}
	if c.get("/api/prompt-apps/"+esc(id)).Want(200).Obj()["name"] != "renamed" {
		t.Fatalf("PUT did not persist")
	}

	// route: DELETE /api/prompt-apps/:id
	r := c.del("/api/prompt-apps/" + esc(id)).Want(204)
	if len(r.Body) != 0 {
		t.Fatalf("DELETE body %q", r.Body)
	}
	c.get("/api/prompt-apps/" + esc(id)).Want(404)
}

func TestCtPromptAppsValidation(t *testing.T) {
	c := newClient(t)
	// route: POST /api/prompt-apps
	for _, body := range []map[string]any{{}, {"name": "x"}, {"promptTemplate": "y"}, {"name": "", "promptTemplate": "y"}} {
		if c.post("/api/prompt-apps", body).Want(400).Obj()["error"] != "Missing required fields: name and promptTemplate" {
			t.Fatalf("POST %v", body)
		}
	}
	missing := uniq("nope")
	// route: GET /api/prompt-apps/:id
	if c.get("/api/prompt-apps/"+missing).Want(404).Obj()["error"] != "Prompt app not found" {
		t.Fatalf("GET unknown")
	}
	// route: PUT /api/prompt-apps/:id
	if c.put("/api/prompt-apps/"+missing, map[string]any{"name": "x"}).Want(404).Obj()["error"] != "Prompt app not found" {
		t.Fatalf("PUT unknown")
	}
	// route: DELETE /api/prompt-apps/:id
	if c.del("/api/prompt-apps/"+missing).Want(404).Obj()["error"] != "Prompt app not found" {
		t.Fatalf("DELETE unknown")
	}
	// route: POST /api/prompt-apps/:id/execute
	if c.post("/api/prompt-apps/"+missing+"/execute", map[string]any{}).Want(404).Obj()["error"] != "Prompt app not found" {
		t.Fatalf("execute unknown")
	}
	// route: GET /api/prompt-apps/:id/executions
	if n := len(c.get("/api/prompt-apps/" + missing + "/executions").Want(200).Arr()); n != 0 {
		t.Fatalf("executions of an unknown app: %d", n)
	}
}

func TestCtPromptAppsReorder(t *testing.T) {
	c := newClient(t)
	a := ctPromptApp(t, c, nil)
	b := ctPromptApp(t, c, nil)
	ida, idb := str(a["id"]), str(b["id"])
	// route: PUT /api/prompt-apps/reorder
	r := c.put("/api/prompt-apps/reorder", map[string]any{"orderedIds": []string{idb, ida}}).Want(200).Obj()
	assertShape(t, "PUT /api/prompt-apps/reorder", r, obj{"success": true})
	if dig(c.get("/api/prompt-apps/"+esc(idb)).Want(200).Obj(), "sortOrder") != 0.0 ||
		dig(c.get("/api/prompt-apps/"+esc(ida)).Want(200).Obj(), "sortOrder") != 1.0 {
		t.Fatalf("reorder did not set sortOrder by position")
	}
	pos := map[string]int{}
	for i, x := range c.get("/api/prompt-apps").Want(200).Arr() {
		pos[str(dig(x, "id"))] = i
	}
	if pos[idb] > pos[ida] {
		t.Fatalf("list order after reorder: b at %d, a at %d", pos[idb], pos[ida])
	}
	for _, body := range []any{map[string]any{}, map[string]any{"orderedIds": 3}} {
		if c.put("/api/prompt-apps/reorder", body).Want(400).Obj()["error"] != "orderedIds must be an array" {
			t.Fatalf("reorder %v", body)
		}
	}
}

func TestCtPromptAppsExecute(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")
	app := ctPromptApp(t, c, map[string]any{
		"promptTemplate": "Do {{task}} with ｛｛ tool ｝｝ ok={{ ok }} n={{n}} keep={{other}} rx={{a.b}}",
		"model":          "ct-provider:ct-model", "reasoningEffort": "low", "tools": []string{"bash"},
	})
	id := str(app["id"])

	mark := ws.mark()
	// route: POST /api/prompt-apps/:id/execute
	res := c.post("/api/prompt-apps/"+esc(id)+"/execute", map[string]any{
		"inputValues":     map[string]any{"task": "X", "tool": "Y", "ok": true, "n": 3, "a.b": "dot"},
		"attachmentCount": 2,
	}).Want(201).Obj()
	assertShape(t, "POST /api/prompt-apps/:id/execute", res, obj{
		"execution": promptAppExecutionShape, "thread": "object", "generatedPrompt": "string",
	})
	threadID := str(dig(res, "thread", "id"))
	t.Cleanup(func() { c.del("/api/threads/" + esc(threadID)) })
	// Placeholders: half- and fullwidth braces, whitespace, booleans as
	// Yes/No, regex metacharacters in keys; unknown placeholders stay.
	want := "Do X with Y ok=Yes n=3 keep={{other}} rx=dot"
	if res["generatedPrompt"] != want {
		t.Fatalf("generatedPrompt %q, want %q", res["generatedPrompt"], want)
	}
	assertShape(t, "execute thread", res["thread"], obj{
		"id": "string", "title": app["name"], "promptAppId": id, "model": "ct-provider:ct-model",
		"reasoningEffort": "low", "tools": arr{"string"}, "isIncognito": false, "workspaceId": "string",
	})
	ex := res["execution"].(map[string]any)
	assertShape(t, "execution", ex, obj{"promptAppId": id, "threadId": threadID, "generatedPrompt": want, "attachmentCount": 2.0})
	if dig(ex, "inputValues", "task") != "X" || dig(ex, "inputValues", "ok") != true {
		t.Fatalf("inputValues: %v", ex["inputValues"])
	}

	// route: WS /ws/threads
	ws.waitFor(mark, 5*time.Second, "thread_created for the execution's thread", func(m map[string]any) bool {
		return m["type"] == "thread_created" && dig(m, "data", "id") == threadID
	})
	// The thread is a real thread.
	th := c.get("/api/threads/" + esc(threadID)).Want(200).Obj()
	if str(dig(th, "promptAppId")) != id && str(dig(th, "thread", "promptAppId")) != id {
		t.Fatalf("GET thread: promptAppId missing: %.300v", th)
	}

	// No inputValues: the template is used as-is, defaults apply.
	app2 := ctPromptApp(t, c, map[string]any{"promptTemplate": "plain {{x}}"})
	res2 := c.post("/api/prompt-apps/"+esc(str(app2["id"]))+"/execute", map[string]any{}).Want(201).Obj()
	t.Cleanup(func() { c.del("/api/threads/" + esc(str(dig(res2, "thread", "id")))) })
	if res2["generatedPrompt"] != "plain {{x}}" || dig(res2, "execution", "attachmentCount") != 0.0 ||
		dig(res2, "thread", "model") != nil || dig(res2, "thread", "reasoningEffort") != "medium" {
		t.Fatalf("execute without inputs: %v", res2)
	}

	// route: GET /api/prompt-apps/:id/executions
	c.post("/api/prompt-apps/"+esc(id)+"/execute", map[string]any{"inputValues": map[string]any{"task": "second"}}).Want(201)
	exs := c.get("/api/prompt-apps/" + esc(id) + "/executions").Want(200).Arr()
	assertShape(t, "GET executions", exs, arr{promptAppExecutionShape})
	if len(exs) != 2 {
		t.Fatalf("executions: %d, want 2", len(exs))
	}
	for _, x := range exs {
		tid := str(dig(x, "threadId"))
		if tid != threadID {
			t.Cleanup(func() { c.del("/api/threads/" + esc(tid)) })
		}
	}
	// Newest first.
	if dig(exs[0], "inputValues", "task") != "second" {
		t.Fatalf("executions not newest-first: %v", exs)
	}
	if n := len(c.get("/api/prompt-apps/" + esc(id) + "/executions?limit=1").Want(200).Arr()); n != 1 {
		t.Fatalf("limit=1 gave %d", n)
	}
}
