//go:build contract

package contract

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

func ctSupportSession(t *testing.T, c *ctClient) string {
	t.Helper()
	s := c.post("/api/support/session", nil).Want(200).Obj()
	id := str(s["id"])
	if !strings.HasPrefix(id, "sup_") {
		t.Fatalf("support session id %q, want sup_…", id)
	}
	t.Cleanup(func() { c.del("/api/support/session/" + esc(id)) })
	return id
}

// supportEvents posts a message and returns the SSE events.
func supportEvents(t *testing.T, c *ctClient, id, text string) []map[string]any {
	t.Helper()
	r := c.post("/api/support/session/"+esc(id)+"/message", map[string]any{"text": text}).Want(200)
	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("support message Content-Type %q", ct)
	}
	return sseData(t, r.Body)
}

func eventTypes(evs []map[string]any) []string {
	out := make([]string, len(evs))
	for i, e := range evs {
		out[i] = str(e["type"])
	}
	return out
}

func TestSupportSessionAndExports(t *testing.T) {
	c := newClient(t)
	// route: POST /api/support/session
	a := ctSupportSession(t, c)
	b := ctSupportSession(t, c)
	if a == b {
		t.Fatalf("two sessions share id %s", a)
	}
	// route: DELETE /api/support/session/:id
	assertShape(t, "destroy", c.del("/api/support/session/"+esc(b)).Want(200).Obj(), obj{"destroyed": true})
	// Destroying an unknown session is not an error.
	assertShape(t, "destroy unknown", c.del("/api/support/session/"+uniq("sup_ct")).Want(200).Obj(), obj{"destroyed": true})

	// route: GET /api/support/exports/:kind
	for _, kind := range []string{"version", "errors", "tasks", "rearview"} {
		assertShape(t, "export "+kind, c.get("/api/support/exports/"+kind).Want(200).Obj(), obj{"title": "string", "text": "string"})
	}
	errContains(t, c.get("/api/support/exports/secrets").Want(400), "unknown export kind")
}

func TestSupportMessageValidationAndDefense(t *testing.T) {
	c := newClient(t)
	id := ctSupportSession(t, c)
	// route: POST /api/support/session/:id/message
	errContains(t, c.post("/api/support/session/"+esc(id)+"/message", map[string]any{}).Want(400), "text is required")
	errContains(t, c.post("/api/support/session/"+esc(id)+"/message", map[string]any{"text": "   "}).Want(400), "text is required")

	// A key-shaped string never leaves the machine.
	r := c.post("/api/support/session/"+esc(id)+"/message", map[string]any{"text": "my key is sk-" + strings.Repeat("a", 24)}).Want(422).Obj()
	assertShape(t, "secret shape", r, obj{"error": "blocked_by_defense", "flags": arr{obj{"severity": "terminate", "rule": "string", "reason": "string"}}})
	if str(dig(r, "flags", 0, "rule")) != "secret_shape" {
		t.Fatalf("flags %v, want secret_shape", r["flags"])
	}
	r = c.post("/api/support/session/"+esc(id)+"/message", map[string]any{"text": "-----BEGIN RSA PRIVATE KEY-----\nx"}).Want(422).Obj()
	if str(dig(r, "flags", 0, "rule")) != "private_key" {
		t.Fatalf("flags %v, want private_key", r["flags"])
	}

	// Nor does a configured provider's own API key, whatever its shape.
	key := "ctown" + strings.ReplaceAll(uniq("k"), "-", "")
	pid := uniq("ct-supkey")
	c.post("/api/providers", map[string]any{"id": pid, "name": "CT supkey", "type": "custom", "apiKey": key, "baseURL": "http://127.0.0.1:1/v1", "enabled": false, "models": []string{"m"}}).Want(201)
	t.Cleanup(func() { c.del("/api/providers/" + esc(pid)) })
	r = c.post("/api/support/session/"+esc(id)+"/message", map[string]any{"text": "here: " + key}).Want(422).Obj()
	if str(dig(r, "flags", 0, "rule")) != "own_api_key" {
		t.Fatalf("flags %v, want own_api_key", r["flags"])
	}
}

func TestSupportMessageOffline(t *testing.T) {
	c := newClient(t)
	ctPatchSettingsUndo(t, c, map[string]any{"chat": map[string]any{"defaultModel": ""}})
	id := ctSupportSession(t, c)

	// No model configured is not an error: the offline triage answers.
	evs := supportEvents(t, c, id, "Alma cannot connect to my provider")
	got := strings.Join(eventTypes(evs), ",")
	if !strings.HasPrefix(got, "mode,delta") || !strings.HasSuffix(got, "done") {
		t.Fatalf("offline events %s, want mode,delta…,done", got)
	}
	assertShape(t, "mode", evs[0], obj{"type": "mode", "mode": "offline", "reason": "no_model"})
	assertShape(t, "delta", evs[1], obj{"type": "delta", "text": "string"})
	if str(evs[1]["text"]) == "" {
		t.Fatalf("empty triage reply")
	}
	assertShape(t, "done", evs[len(evs)-1], obj{"type": "done", "terminated": "null"})

	// An unknown session answers inside the stream.
	evs = supportEvents(t, c, uniq("sup_ct"), "hello")
	if len(evs) != 1 {
		t.Fatalf("unknown session events %v", evs)
	}
	assertShape(t, "unknown session", evs[0], obj{"type": "error", "message": "string"})
	if !strings.Contains(str(evs[0]["message"]), "support session not found") {
		t.Fatalf("unknown session message %v", evs[0])
	}
}

func TestSupportMessageWithModel(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	ctPatchSettingsUndo(t, c, map[string]any{"chat": map[string]any{"defaultModel": model}})
	id := ctSupportSession(t, c)

	llm.Enqueue(mockllm.Reply{Text: "ct support answer here"})
	evs := supportEvents(t, c, id, "how do I add a provider?")
	var text strings.Builder
	for _, e := range evs {
		if e["type"] == "delta" {
			text.WriteString(str(e["text"]))
		}
		if e["type"] == "mode" {
			t.Fatalf("model answered but a mode event was sent: %v", evs)
		}
	}
	if text.String() != "ct support answer here" {
		t.Fatalf("support deltas %q", text.String())
	}
	assertShape(t, "done", evs[len(evs)-1], obj{"type": "done", "terminated": "null"})
	// The support model is tool-less and sees the user's text.
	reqs := llm.RequestsOf(mockllm.KindChat)
	if len(reqs) != 1 || !strings.Contains(string(reqs[0].Body), "how do I add a provider?") {
		t.Fatalf("support model requests: %d", len(reqs))
	}
	if _, ok := reqs[0].JSON["tools"]; ok {
		t.Fatalf("support model was given tools: %s", reqs[0].Body)
	}

	// A model that fails before speaking falls back to the triage reply.
	llm.Enqueue(mockllm.Reply{Status: 400, ErrorMessage: "ct bad request"})
	evs = supportEvents(t, c, id, "it still fails")
	got := strings.Join(eventTypes(evs), ",")
	if !strings.HasPrefix(got, "mode,delta") || !strings.HasSuffix(got, "done") {
		t.Fatalf("model_failed events %s", got)
	}
	assertShape(t, "mode", evs[0], obj{"type": "mode", "mode": "offline", "reason": "model_failed"})
}
