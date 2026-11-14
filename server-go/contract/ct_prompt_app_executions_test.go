//go:build contract

package contract

import (
	"testing"
)

func TestCtPromptAppExecutionsGetDelete(t *testing.T) {
	c := newClient(t)
	app := ctPromptApp(t, c, map[string]any{"promptTemplate": "hi {{who}}"})
	res := c.post("/api/prompt-apps/"+esc(str(app["id"]))+"/execute", map[string]any{"inputValues": map[string]any{"who": "you"}}).Want(201).Obj()
	threadID := str(dig(res, "thread", "id"))
	t.Cleanup(func() { c.del("/api/threads/" + esc(threadID)) })
	exID := str(dig(res, "execution", "id"))

	// route: GET /api/prompt-app-executions/:id
	got := c.get("/api/prompt-app-executions/" + esc(exID)).Want(200).Obj()
	assertShape(t, "GET /api/prompt-app-executions/:id", got, promptAppExecutionShape)
	assertShape(t, "execution", got, obj{"id": exID, "promptAppId": app["id"], "threadId": threadID, "generatedPrompt": "hi you"})

	// route: DELETE /api/prompt-app-executions/:id
	r := c.del("/api/prompt-app-executions/" + esc(exID)).Want(204)
	if len(r.Body) != 0 {
		t.Fatalf("DELETE body %q", r.Body)
	}
	if c.get("/api/prompt-app-executions/"+esc(exID)).Want(404).Obj()["error"] != "Execution not found" {
		t.Fatalf("GET deleted execution")
	}
	if c.del("/api/prompt-app-executions/"+esc(exID)).Want(404).Obj()["error"] != "Execution not found" {
		t.Fatalf("DELETE deleted execution")
	}
	// Deleting the execution leaves its thread.
	c.get("/api/threads/" + esc(threadID)).Want(200)
	if n := len(c.get("/api/prompt-apps/" + esc(str(app["id"])) + "/executions").Want(200).Arr()); n != 0 {
		t.Fatalf("app still lists %d executions", n)
	}
}

func TestCtPromptAppExecutionsLifecycle(t *testing.T) {
	c := newClient(t)
	app := ctPromptApp(t, c, nil)
	appID := str(app["id"])
	res := c.post("/api/prompt-apps/"+esc(appID)+"/execute", map[string]any{}).Want(201).Obj()
	threadID := str(dig(res, "thread", "id"))
	exID := str(dig(res, "execution", "id"))
	t.Cleanup(func() { c.del("/api/threads/" + esc(threadID)) })

	// route: GET /api/prompt-app-executions/:id
	// Deleting the thread detaches the execution (thread_id ON DELETE SET NULL).
	c.del("/api/threads/" + esc(threadID)).Want(200, 204)
	got := c.get("/api/prompt-app-executions/" + esc(exID)).Want(200).Obj()
	if got["threadId"] != nil {
		t.Fatalf("execution after its thread was deleted: threadId=%v", got["threadId"])
	}
	// Deleting the app cascades to its executions.
	c.del("/api/prompt-apps/" + esc(appID)).Want(204)
	c.get("/api/prompt-app-executions/" + esc(exID)).Want(404)
}
