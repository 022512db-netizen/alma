package deepseek

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
)

// With UserImages (as Alma's turns use it) a user message with an image
// reaches DeepSeek's chat endpoint as an
// image_url part instead of being dropped; a text-only message keeps the
// plain string content. (Discord: 琪露诺)
func TestConvertMessagesKeepsUserImages(t *testing.T) {
	prompt := provider.Prompt{
		{Role: provider.RoleUser, Content: []provider.Part{{Type: provider.PartText, Text: "plain"}}},
		{Role: provider.RoleUser, Content: []provider.Part{
			{Type: provider.PartText, Text: "what is this"},
			{Type: provider.PartFile, MediaType: "image/png", Data: provider.DataFromBase64("iVBORw0KGgo=")},
			{Type: provider.PartFile, MediaType: "image/jpeg", Data: provider.DataFromURL("https://example.com/a.jpg")},
		}},
	}
	if got := jsjson.MarshalString(must(convertMessages(prompt, nil, "deepseek-v4.1-flash", false))); strings.Contains(got, "image_url") {
		t.Fatalf("without UserImages the SDK's text-only form changed: %s", got)
	}
	msgs, warnings := convertMessages(prompt, nil, "deepseek-v4.1-flash", true)
	got := jsjson.MarshalString(msgs)
	want := `[{"role":"user","content":"plain"},{"role":"user","content":[{"type":"text","text":"what is this"},` +
		`{"type":"image_url","image_url":{"url":"data:image/png;base64,iVBORw0KGgo="}},` +
		`{"type":"image_url","image_url":{"url":"https://example.com/a.jpg"}}]}]`
	if got != want {
		t.Fatalf("messages\n got %s\nwant %s", got, want)
	}
	for _, w := range warnings {
		if strings.Contains(w.Feature, "user message") {
			t.Fatalf("unexpected warning %+v", w)
		}
	}
}

func must(msgs []any, _ []provider.Warning) []any { return msgs }
