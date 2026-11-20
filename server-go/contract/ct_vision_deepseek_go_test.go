//go:build contract

package contract

import "testing"

// TestCtVisionPastedImageDeepSeekChat: an image pasted for a model on
// DeepSeek's own provider that the user marked as seeing images reaches
// the model as an image_url part. Go only: Node's @ai-sdk/deepseek keeps
// a user message's text alone and drops the image without a word.
// (Discord: 琪露诺)
func TestCtVisionPastedImageDeepSeekChat(t *testing.T) {
	if ctServer() != "go" {
		t.Skip("Go only: Node (node mode, go-proxy) drops the image")
	}
	ctVisionPaste(t, newClient(t), ctLLM(t), "deepseek", "deepseek-v4.1-flash",
		map[string]any{"functionCalling": true, "vision": true})
}
