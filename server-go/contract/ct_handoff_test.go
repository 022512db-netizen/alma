//go:build contract

package contract

import (
	"testing"
)

// pbHandoffMounted reports whether the loopback handoff endpoints exist on
// this server. Node mounts them only for the headless server
// (ALMA_HEADLESS=1) or a dev build with ALMA_DEV_LOCAL_HANDOFF=1; otherwise
// they are reachable only through the authenticated E2E relay, and the
// unauthenticated HTTP server must answer 404 so that no local client can
// approve tools.
func pbHandoffMounted(t *testing.T, c *ctClient, path string) bool {
	t.Helper()
	r := c.get(path).Want(200, 404)
	if r.Status == 404 {
		assertShape(t, "unmounted "+path, r.Obj(), obj{"error": "Route not found"})
		for _, body := range []any{map[string]any{}, map[string]any{"requestId": "x", "response": map[string]any{"action": "deny"}}} {
			assertShape(t, "unmounted POST "+path, c.post(path, body).Want(404).Obj(), obj{"error": "Route not found"})
		}
		t.Logf("%s is not mounted on this server (not headless): asserted the 404 contract", path)
		return false
	}
	return true
}

func TestHandoffUserQuestions(t *testing.T) {
	c := newClient(t)
	const p = "/api/handoff/user-questions"
	// route: GET /api/handoff/user-questions
	// route: POST /api/handoff/user-questions
	if !pbHandoffMounted(t, c, p) {
		return
	}
	assertShape(t, "pending questions", c.get(p).Want(200).JSON(), arr{obj{"requestId": "string", "questions": "array"}})
	for _, bad := range []any{
		map[string]any{},
		[]any{1},
		map[string]any{"requestId": 1, "response": map[string]any{"action": "cancel"}},
		map[string]any{"requestId": "x", "response": "accept"},
	} {
		assertShape(t, "bad question response", c.post(p, bad).Want(400).Obj(), obj{"error": "Invalid question response"})
	}
	assertShape(t, "bad action", c.post(p, map[string]any{"requestId": "x", "response": map[string]any{"action": "maybe"}}).Want(400).Obj(),
		obj{"error": "Invalid question action"})
	assertShape(t, "accept w/o answers", c.post(p, map[string]any{"requestId": "x", "response": map[string]any{"action": "accept"}}).Want(400).Obj(),
		obj{"error": "Answers required"})
	assertShape(t, "bad answers", c.post(p, map[string]any{"requestId": "x", "response": map[string]any{"action": "accept", "answers": []any{map[string]any{"selected": "a"}}}}).Want(400).Obj(),
		obj{"error": "Invalid answers"})
	// A well-formed answer to a question nobody asked: 409 {ok:false}.
	assertShape(t, "unknown request", c.post(p, map[string]any{"requestId": uniq("ct-q"), "response": map[string]any{"action": "accept", "answers": []any{map[string]any{"selected": []string{"a"}}}}}).Want(409).Obj(),
		obj{"ok": false})
	assertShape(t, "unknown request (cancel)", c.post(p, map[string]any{"requestId": uniq("ct-q"), "response": map[string]any{"action": "cancel"}}).Want(409).Obj(),
		obj{"ok": false})
}

func TestHandoffToolApprovals(t *testing.T) {
	c := newClient(t)
	const p = "/api/handoff/tool-approvals"
	// route: GET /api/handoff/tool-approvals
	// route: POST /api/handoff/tool-approvals
	if !pbHandoffMounted(t, c, p) {
		return
	}
	assertShape(t, "pending approvals", c.get(p).Want(200).JSON(), arr{obj{"requestId": "string"}})
	for _, bad := range []any{
		map[string]any{},
		map[string]any{"requestId": "x"},
		map[string]any{"requestId": "x", "response": []any{}},
	} {
		assertShape(t, "bad approval", c.post(p, bad).Want(400).Obj(), obj{"error": "Invalid approval response"})
	}
	for _, resp := range []map[string]any{{"action": "approve"}, {"action": "deny_with_reason", "reason": 3}} {
		assertShape(t, "bad approval action", c.post(p, map[string]any{"requestId": "x", "response": resp}).Want(400).Obj(),
			obj{"error": "Invalid approval action"})
	}
	assertShape(t, "unknown approval", c.post(p, map[string]any{"requestId": uniq("ct-a"), "response": map[string]any{"action": "deny_with_reason", "reason": "no"}}).Want(409).Obj(),
		obj{"ok": false})
}
