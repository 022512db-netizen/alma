package acp

import (
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
)

func TestConvertMessagesToACPConsecutiveTrailingUsers(t *testing.T) {
	prompt := provider.Prompt{
		{Role: provider.RoleUser, Content: []provider.Part{{Type: provider.PartText, Text: "initial task"}}},
		{Role: provider.RoleAssistant, Content: []provider.Part{{Type: provider.PartText, Text: "working on it"}}},
		{Role: provider.RoleUser, Content: []provider.Part{{Type: provider.PartText, Text: "pause now"}}},
		{Role: provider.RoleUser, Content: []provider.Part{{Type: provider.PartText, Text: "switch to plan B"}}},
	}
	blocks := ConvertMessagesToACP(prompt, false)
	if len(blocks) != 2 {
		t.Fatalf("got %d blocks, want 2: %s", len(blocks), jsjson.MarshalString(blocks))
	}
	b0, _ := blocks[0].(*jsjson.Object)
	b1, _ := blocks[1].(*jsjson.Object)
	if b0.GetString("text") != "pause now" || b1.GetString("text") != "switch to plan B" {
		t.Fatalf("got %q and %q", b0.GetString("text"), b1.GetString("text"))
	}
}
