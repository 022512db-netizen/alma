package compaction

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestImageTokenEstimation(t *testing.T) {
	// ~250KB PNG -> ~330k base64 chars
	bigBase64 := strings.Repeat("iVBORw0KGgoAAAANSUhEUg", 15_000)
	dataURL := "data:image/png;base64," + bigBase64

	t.Run("EstimateTokensFromText sanitizes embedded data:image URLs", func(t *testing.T) {
		got := EstimateTokensFromText("Look at this:\n![shot](" + dataURL + ")\nDone.")
		if got < NativeImageTokenEstimate || got > NativeImageTokenEstimate+100 {
			t.Fatalf("got %d tokens, want ~%d", got, NativeImageTokenEstimate)
		}
	})

	t.Run("StringifyWithBinaryPlaceholders normalizes data URLs, image_base64, image_cache_file, and b64_json", func(t *testing.T) {
		for name, raw := range map[string]string{
			"data-url":    `{"url":"` + dataURL + `"}`,
			"image-b64":   `{"is_image":true,"image_base64":"` + bigBase64 + `"}`,
			"cache-file":  `{"is_image":true,"image_cache_file":"inline-shot.png"}`,
			"b64-json":    `{"b64_json":"` + bigBase64 + `"}`,
			"screenshot":  `{"screenshot":"` + bigBase64 + `"}`,
			"mcp-content": `{"content":[{"type":"image","data":"` + bigBase64 + `","mimeType":"image/png"}]}`,
		} {
			v, err := jsonx.Parse([]byte(raw))
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			tok := EstimateTokensFromText(StringifyWithBinaryPlaceholders(v))
			if tok < NativeImageTokenEstimate || tok > NativeImageTokenEstimate+100 {
				t.Errorf("%s: got %d tokens, want ~%d", name, tok, NativeImageTokenEstimate)
			}
		}
	})

	t.Run("SanitizeStringForTokenEstimate normalizes serialized JSON tool output", func(t *testing.T) {
		raw := `{"success":true,"image_base64":"` + bigBase64 + `"}`
		tok := EstimateTokensFromText(SanitizeStringForTokenEstimate(raw))
		if tok < NativeImageTokenEstimate || tok > NativeImageTokenEstimate+100 {
			t.Fatalf("got %d tokens, want ~%d", tok, NativeImageTokenEstimate)
		}
	})

	t.Run("IsImageFilePart recognizes mediaType, mimeType, and data:image URLs", func(t *testing.T) {
		for _, raw := range []string{
			`{"type":"file","mediaType":"image/png","url":"/api/gallery/cache/a.png"}`,
			`{"type":"file","mimeType":"image/jpeg","data":"abc"}`,
			`{"type":"file","url":"data:image/webp;base64,AAAA"}`,
			`{"type":"file","data":"data:image/png;base64,AAAA"}`,
		} {
			v, _ := jsonx.Parse([]byte(raw))
			if !IsImageFilePart(v.(*jsonx.Object)) {
				t.Errorf("expected image file part: %s", raw)
			}
		}
		for _, raw := range []string{
			`{"type":"file","mediaType":"application/pdf","data":"abc"}`,
			`{"type":"file","mediaType":"text/plain","data":"abcdefghij"}`,
			`{"type":"file","data":"abcde"}`,
		} {
			v, _ := jsonx.Parse([]byte(raw))
			if IsImageFilePart(v.(*jsonx.Object)) {
				t.Errorf("unexpected image file part: %s", raw)
			}
		}
	})
}
