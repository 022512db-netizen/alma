package turns

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
)

func marshalMsgs(t *testing.T, m []ai.ModelMessage) string {
	t.Helper()
	b, err := jsjson.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRefreshCacheMarkers(t *testing.T) {
	cc := func() provider.ProviderOptions {
		return provider.ProviderOptions{"openaiCompatible": jsjson.Obj("cache_control", jsjson.Obj("type", "ephemeral"))}
	}
	msgs := []ai.ModelMessage{
		{Role: "system", Content: "sys", ProviderOptions: cc()},
		{Role: "user", Parts: []ai.ModelPart{{Type: "text", Text: "q", ProviderOptions: cc()}}},
		{Role: "assistant", Parts: []ai.ModelPart{{Type: "tool-call", ToolCallID: "c", ToolName: "x", Input: jsjson.NewObject(),
			ProviderOptions: provider.ProviderOptions{"openaiCompatible": jsjson.Obj("cache_control", jsjson.Obj("type", "ephemeral"), "keep", 1)}}}},
		{Role: "tool", Parts: []ai.ModelPart{{Type: "tool-result", ToolCallID: "c", ToolName: "x", Output: &provider.ToolResultOutput{Type: "text", Value: "r"}}}},
	}
	before := marshalMsgs(t, msgs)
	out := refreshCacheMarkers(msgs, "custom")
	if marshalMsgs(t, msgs) != before {
		t.Fatal("input mutated")
	}
	// System untouched; the user marker stripped; the last two marked on their last part.
	if out[0].ProviderOptions == nil || out[1].Parts[0].ProviderOptions != nil {
		t.Fatalf("system/user: %s", marshalMsgs(t, out))
	}
	a := out[2].Parts[0].ProviderOptions["openaiCompatible"]
	if a == nil || !a.Has("cache_control") || !a.Has("keep") {
		t.Fatalf("assistant: %s", marshalMsgs(t, out))
	}
	if o := out[3].Parts[0].ProviderOptions["openaiCompatible"]; o == nil || !o.Has("cache_control") {
		t.Fatalf("tool: %s", marshalMsgs(t, out))
	}
	if !strings.Contains(marshalMsgs(t, out), `"anthropic":{"cacheControl":{"type":"ephemeral"}}`) {
		t.Fatalf("every provider's marker is merged: %s", marshalMsgs(t, out))
	}

	// anthropic: message level.
	out = refreshCacheMarkers(msgs, "anthropic")
	if out[3].Parts[0].ProviderOptions != nil || out[3].ProviderOptions["anthropic"] == nil || out[2].ProviderOptions["anthropic"] == nil {
		t.Fatalf("anthropic: %s", marshalMsgs(t, out))
	}
	// An all-cache part option set strips to nothing (and an empty namespace goes too).
	po, changed := stripCacheProviderOptions(provider.ProviderOptions{"anthropic": jsjson.NewObject(), "openaiCompatible": jsjson.Obj("cache_control", 1)})
	if !changed || po != nil {
		t.Fatalf("strip = %v %v", po, changed)
	}
	po2 := provider.ProviderOptions{"anthropic": jsjson.NewObject()}
	if got, changed := stripCacheProviderOptions(po2); changed || len(got) != 1 {
		t.Fatal("unchanged options come back as they were")
	}
}

func TestStripImagesForNonVisionModel(t *testing.T) {
	yes, no := true, false
	msgs := []ai.ModelMessage{
		{Role: "user", Parts: []ai.ModelPart{{Type: "text", Text: "look"}, {Type: "file", MediaType: "image/png", Data: "AAAA"}}},
		{Role: "tool", Parts: []ai.ModelPart{{Type: "tool-result", ToolCallID: "c", ToolName: "Screenshot", Output: &provider.ToolResultOutput{
			Type: "content", Content: []provider.ToolResultContent{{Type: "text", Text: "shot"}, {Type: "image-data", MediaType: "image/png"}}}}}},
	}
	if !messagesContainImages(msgs) {
		t.Fatal("images expected")
	}
	if got := stripImagesForNonVisionModel(msgs, &yes); &got[0] != &msgs[0] {
		t.Fatal("vision=true keeps the images")
	}
	out := stripImagesForNonVisionModel(msgs, &no)
	if messagesContainImages(out) || !messagesContainImages(msgs) {
		t.Fatal("strip must copy, not mutate")
	}
	if out[0].Parts[1].Text != toolImageNoticeUnsupported || out[1].Parts[0].Output.Content[1].Text != toolImageNoticeUnsupported || out[1].Parts[0].Output.Content[0].Text != "shot" {
		t.Fatalf("out = %s", marshalMsgs(t, out))
	}
	out = stripImagesForNonVisionModel(msgs, nil)
	if out[0].Parts[1].Type != "file" || out[1].Parts[0].Output.Content[1].Text != toolImageNoticeUnconfirmed {
		t.Fatalf("unconfirmed: the user's image goes, the tool's gets the notice: %s", marshalMsgs(t, out))
	}
}
