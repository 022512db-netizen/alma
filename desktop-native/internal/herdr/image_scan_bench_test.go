package herdr

import (
	"slices"
	"testing"
)

const benchPlainReply = `Here is a detailed analysis of the scroll performance issue across the macOS rendering pipeline.

We inspected the main thread samples during a 45-second continuous wheel scroll at 50 events per second on a 120Hz display.
The text layout cache and markdown parser showed reuse paths, while uncached scans in the Herdr visible build path ran every frame.

1. Check internal/app/hdc_items.go and internal/app/tool_group_summary.go for repeated scans.
2. Check third_party/mygo/ui/paint.go for overlayBarAlpha and textForeground.
3. Verify Metal render pass splits caused by BackdropBlur on floating controls over scrolling regions.

Everything compiles cleanly and all unit tests pass without regressions across macOS, Linux, and Windows.`

const benchImageReply = `Captured two screenshots during verification:
- Wide layout: /private/tmp/alma-verify/wide-top.png
- Compact layout: ~/Desktop/compact-view.JPG
See also https://example.com/not-local.png and internal/app/hdc_items.go for details.`

func TestUploadImagesInAndImagePathsInFastPathEdgeCases(t *testing.T) {
	// Mixed-case upload paths must still match through fast pre-checks.
	ups, rest := UploadImagesIn(`C:\Users\zoe\AppData\Roaming\Alma\HERDR\UPLOADS\Shot.JPEG check this`)
	if !slices.Equal(ups, []string{`C:\Users\zoe\AppData\Roaming\Alma\HERDR\UPLOADS\Shot.JPEG`}) || rest != "check this" {
		t.Fatalf("mixed-case upload: ups=%v rest=%q", ups, rest)
	}
	// Near misses must return nil cleanly.
	if ups, rest := UploadImagesIn("mentioning herdr and uploads separately without slash.png"); len(ups) != 0 || rest == "" {
		t.Fatalf("unexpected upload match: %v", ups)
	}
	if got := ImagePathsIn("plain text mentioning photo.png without any slash"); len(got) != 0 {
		t.Fatalf("unexpected image path match: %v", got)
	}
	// Deduplication across 3+ distinct paths and all supported extensions (case-insensitive).
	got := ImagePathsIn("/tmp/a.PNG /tmp/b.jpeg /tmp/a.PNG ~/c.WebP /tmp/d.HEIC /tmp/e.GiF /tmp/b.jpeg")
	want := []string{"/tmp/a.PNG", "/tmp/b.jpeg", "~/c.WebP", "/tmp/d.HEIC", "/tmp/e.GiF"}
	if !slices.Equal(got, want) {
		t.Fatalf("ImagePathsIn = %v, want %v", got, want)
	}
}

func BenchmarkUploadImagesIn_NoMatch(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		ups, rest := UploadImagesIn(benchPlainReply)
		if len(ups) != 0 || len(rest) == 0 {
			b.Fatal("unexpected result")
		}
	}
}

func BenchmarkImagePathsIn_NoMatch(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		if got := ImagePathsIn(benchPlainReply); len(got) != 0 {
			b.Fatalf("unexpected match: %v", got)
		}
	}
}

func BenchmarkImagePathsIn_WithImages(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		if got := ImagePathsIn(benchImageReply); len(got) != 2 {
			b.Fatalf("got %d paths, want 2", len(got))
		}
	}
}
