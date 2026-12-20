package modelcaps

import (
	"fmt"
	"testing"
)

// TestMemoRegexpMatches checks a memoized pattern answers as the pattern
// does, on first sight, from the memo, and after the memo starts over.
func TestMemoRegexpMatches(t *testing.T) {
	ids := []string{"", "gpt-4o", "openai/gpt-4o-mini", "o3", "x/o3-pro-2025-01-31", "claude-sonnet-4-5", "gemini-2.5-flash-image",
		"text-embedding-3", "chatgpt-4o-latest", "grok-2-image", "nano-banana-pro", "model-router", "qwen3-vl-plus", "flux.1", "sdxl",
		"dall-e-3", "dall e", "stable diffusion", "deepseek-v3.1-flash", "llama4", "imagen-4", "kimi-k2.5", "ünïcode-vl"}
	pats := []*memoRegexp{visionName, nonFunctionCallingName, functionCallingName, chatgpt4oLatest, imageModel,
		hcNanoBanana, hcGeminiImage, hcGrokImage, hcOpenAIImage, hcModelRouter}
	for round := 0; round < 3; round++ {
		for pi, p := range pats {
			for _, id := range ids {
				if got, want := p.MatchString(id), p.Regexp.MatchString(id); got != want {
					t.Fatalf("round %d pattern %d %q: memo %v, pattern %v", round, pi, id, got, want)
				}
			}
		}
		if round == 1 {
			for i := 0; i <= memoMax; i++ {
				visionName.MatchString(fmt.Sprintf("filler-%d", i))
			}
			if n := len(visionName.seen); n > memoMax {
				t.Fatalf("memo holds %d > %d", n, memoMax)
			}
		}
	}
}
