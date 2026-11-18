//go:build contract

package contract

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// ctVisionProvider creates a provider of type typ (custom is an
// openai-chat gateway, as the reports have it) whose one model, modelID,
// has the given capabilities: the user's capabilityOverrides, or with a
// "catalog" key, the capabilities its /models listing reported.
func ctVisionProvider(t *testing.T, c *ctClient, llm *mockllm.Server, typ, modelID string, caps map[string]any) string {
	t.Helper()
	id := uniq("ct-vision-" + typ)
	base := llm.URL + "/v1"
	if typ == "google" {
		base = llm.URL + "/v1beta"
	}
	body := map[string]any{
		"id": id, "name": "CT vision " + typ, "type": typ, "apiKey": "ct-key",
		"baseURL": base, "enabled": true, "models": []string{modelID},
	}
	if typ == "custom" {
		body["apiFormat"] = "openai-chat"
	}
	c.post("/api/providers", body).Want(201)
	t.Cleanup(func() { c.del("/api/providers/" + esc(id)) })
	m := map[string]any{"id": modelID, "capabilityOverrides": caps}
	if cat, ok := caps["catalog"].(map[string]any); ok {
		m = map[string]any{"id": modelID, "capabilities": cat}
	}
	c.put("/api/providers/"+esc(id)+"/models", map[string]any{"models": []string{modelID}, "availableModels": []any{m}}).Want(200)
	return id + ":" + modelID
}

// TestCtVisionPastedImage: an image pasted into the chat (uploaded, then
// sent as a gallery-cache URL) reaches the main turn's model as an image —
// a gateway's model with vision on or unknown, Gemini, DeepSeek's Responses
// models — not only as the "[Attachment saved: …]" note. (Discord: cheer;
// alma-releases#437)
func TestCtVisionPastedImage(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	vision := map[string]any{"functionCalling": true, "vision": true}
	t.Run("gateway-vision", func(t *testing.T) {
		ctVisionPaste(t, c, llm, "custom", "mosshub/deepseek-v4.1-flash", vision)
	})
	t.Run("gateway-catalog", func(t *testing.T) {
		ctVisionPaste(t, c, llm, "custom", "mosshub/deepseek-v4.1-flash", map[string]any{"catalog": vision})
	})
	t.Run("gateway-unconfirmed", func(t *testing.T) {
		ctVisionPaste(t, c, llm, "custom", "mosshub/deepseek-v4.1-flash", map[string]any{"functionCalling": true})
	})
	t.Run("gemini", func(t *testing.T) { ctVisionPaste(t, c, llm, "google", "gemini-3-flash", vision) })
	t.Run("deepseek-responses", func(t *testing.T) { ctVisionPaste(t, c, llm, "deepseek", "deepseek-v4-flash", vision) })
}

// ctVisionPaste sends a turn with a pasted image to a fresh provider of
// type typ serving modelID and fails unless the model's request carries
// the image.
func ctVisionPaste(t *testing.T, c *ctClient, llm *mockllm.Server, typ, modelID string, caps map[string]any) {
	t.Helper()
	model := ctVisionProvider(t, c, llm, typ, modelID, caps)
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	up := mcRaw(t, "POST", "/api/attachments/image", "image/png", mcPNG, nil).Want(200).Obj()
	tag := uniq("ct-vision-paste-" + typ)
	isTurn := func(r *mockllm.Request) bool {
		return bytes.Contains(r.Body, []byte(tag)) && !bytes.Contains(r.Body, []byte("Generate a concise title"))
	}
	llm.On(isTurn, mockllm.Reply{Text: "seen"})
	ws := wsDial(t, "/ws/threads")
	mark := tfSend(ws, "generate_response", map[string]any{"threadId": tid, "model": model, "enabledMCPServerIds": []any{},
		"userMessage": map[string]any{"role": "user", "parts": []any{
			map[string]any{"type": "text", "text": tag + " what is in the picture"},
			map[string]any{"type": "file", "mediaType": "image/png", "filename": "image.png", "url": str(up["url"])},
		}}})
	evs := turnEvents(t, ws, mark, tid)
	if indexOf(evs, 0, isType("generation_completed")) < 0 {
		t.Fatalf("turn did not complete; types %v", evTypes(evs))
	}
	var req *mockllm.Request
	for _, r := range llm.Requests() {
		if isTurn(&r) {
			r := r
			req = &r
		}
	}
	if req == nil {
		t.Fatal("no request for the turn")
	}
	png := base64.StdEncoding.EncodeToString(mcPNG)
	if !bytes.Contains(req.Body, []byte(png)) || bytes.Contains(req.Body, []byte("image not loaded")) {
		t.Fatalf("the pasted image did not reach the model: %.2500s", req.Body)
	}
}

// TestCtVisionReadImage: Read on an image in the main turn hands the image
// to a vision model — the tool's model output is made in the turn's
// context, where its vision gate reads the turn's vision flag. (alma-releases#437)
func TestCtVisionReadImage(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "shot.png"), mcPNG, 0o644); err != nil {
		t.Fatal(err)
	}
	wsp := ctWorkspace(t, c, dir)
	llm := ctLLM(t)
	model := ctVisionProvider(t, c, llm, "custom", "mosshub/deepseek-v4.1-flash", map[string]any{"functionCalling": true, "vision": true})
	tid := str(ctThread(t, c, map[string]any{"model": model, "workspaceId": str(wsp["id"])})["id"])
	ws := wsDial(t, "/ws/threads")

	load := mockllm.ToolCall{ID: "call_vr_load", Name: "Read", Args: `{}`}
	read := mockllm.ToolCall{ID: "call_vr_read", Name: "Read", Args: `{"file_path":"shot.png"}`}
	llm.On(func(r *mockllm.Request) bool { return r.Stream && r.HasToolResult(read.ID) }, mockllm.Reply{Text: "a dot"})
	llm.Once(func(r *mockllm.Request) bool {
		return r.Stream && r.HasToolResult(load.ID) && !r.HasToolResult(read.ID)
	}, mockllm.Reply{ToolCalls: []mockllm.ToolCall{read}})
	llm.Once(func(r *mockllm.Request) bool {
		return r.Stream && strings.Contains(r.LastUserText(), "ct-vision-read") && !r.HasToolResult(load.ID)
	}, mockllm.Reply{ToolCalls: []mockllm.ToolCall{load}})
	evs := turnEvents(t, ws, generate(t, ws, tid, model, "ct-vision-read look at shot.png"), tid)
	if indexOf(evs, 0, isType("generation_completed")) < 0 {
		t.Fatalf("turn did not complete; types %v", evTypes(evs))
	}
	var follow *mockllm.Request
	for _, r := range llm.RequestsOf(mockllm.KindChat) {
		if r.Stream && r.HasToolResult(read.ID) {
			r := r
			follow = &r
		}
	}
	if follow == nil {
		t.Fatalf("no request with the Read result; types %v", evTypes(evs))
	}
	if !bytes.Contains(follow.Body, []byte(`"image_url"`)) || bytes.Contains(follow.Body, []byte("image not loaded")) ||
		bytes.Contains(follow.Body, []byte("not confirmed to support image input")) {
		t.Fatalf("the Read image did not reach the model: %.3000s", follow.Body)
	}
}
