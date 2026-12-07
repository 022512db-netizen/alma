package app

import "testing"

// A picture, a note, a page or a PDF an agent linked previews in the dock;
// code goes to the editor (Discord: Lifesign).
func TestHdcPreviewsInDock(t *testing.T) {
	for _, p := range []string{"/w/a.png", "/w/b.JPG", "/w/c.svg", "/w/notes.md", "/w/README.markdown", "/w/page.html", "/w/doc.pdf"} {
		if !hdcPreviewsInDock(p) {
			t.Errorf("%s should preview in the dock", p)
		}
	}
	for _, p := range []string{"/w/main.go", "/w/app.tsx", "/w/data.json", "/w/Makefile", "/w/notes.txt"} {
		if hdcPreviewsInDock(p) {
			t.Errorf("%s should open in the editor", p)
		}
	}
}
