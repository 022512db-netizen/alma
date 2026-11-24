package google

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
)

// An image the assistant made is kept in the thread as a data: URL; the next
// turn must send it as inlineData, not fail with "File data URLs in
// assistant messages are not supported" (Discord: Kayphoon).
func TestAssistantDataURLImageBecomesInlineData(t *testing.T) {
	const b64 = "iVBORw0KGgoAAAANSUhEUg=="
	prompt := provider.Prompt{
		{Role: provider.RoleUser, Content: []provider.Part{{Type: provider.PartText, Text: "draw a cat"}}},
		{Role: provider.RoleAssistant, Content: []provider.Part{
			{Type: provider.PartFile, MediaType: "image/png", Data: provider.FileData{Type: "url", URL: "data:image/png;base64," + b64}},
			{Type: provider.PartReasoningFile, MediaType: "image/jpeg", Data: provider.FileData{Type: "url", URL: "data:image/jpeg;base64," + b64}},
		}},
		{Role: provider.RoleUser, Content: []provider.Part{{Type: provider.PartText, Text: "make it blue"}}},
	}
	_, contents, err := convertToGoogleMessages(prompt, convertOptions{})
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	if len(contents) != 3 {
		t.Fatalf("contents = %d, want 3", len(contents))
	}
	got := jsjson.MarshalString(contents[1])
	want := `{"role":"model","parts":[{"inlineData":{"mimeType":"image/png","data":"` + b64 + `"}},` +
		`{"inlineData":{"mimeType":"image/jpeg","data":"` + b64 + `"},"thought":true}]}`
	if got != want {
		t.Fatalf("model turn:\n got %s\nwant %s", got, want)
	}
}

func TestAssistantRemoteURLFileStillUnsupported(t *testing.T) {
	prompt := provider.Prompt{
		{Role: provider.RoleAssistant, Content: []provider.Part{
			{Type: provider.PartFile, MediaType: "image/png", Data: provider.FileData{Type: "url", URL: "https://example.com/a.png"}},
		}},
	}
	_, _, err := convertToGoogleMessages(prompt, convertOptions{})
	if err == nil || !strings.Contains(err.Error(), "assistant messages are not supported") {
		t.Fatalf("err = %v, want unsupported", err)
	}
}
