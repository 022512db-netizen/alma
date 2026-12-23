package web

import "testing"

func TestPastedImage(t *testing.T) {
	for _, c := range []struct {
		name, mime, text string
		want             bool
	}{
		{"image.png", "image/png", "", true},            // a screenshot
		{"image.png", "image/png", "A1\tB1", true},      // cells: the app takes the text
		{"image.png", "image/png", "image.png", false},  // that file, from a file manager
		{"photo.jpg", "image/jpeg", "photo.jpg", false}, // a photo's file
		{"photo.jpg", "image/jpeg", "", false},          // and where no name comes with it
		{"report.pdf", "application/pdf", "", false},
	} {
		if got := pastedImage(c.name, c.mime, c.text); got != c.want {
			t.Errorf("%s (%s) beside %q: %v, want %v", c.name, c.mime, c.text, got, c.want)
		}
	}
}
