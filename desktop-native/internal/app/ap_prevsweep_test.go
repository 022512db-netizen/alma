package app

import "testing"

// A file preview a frame left out goes, page and all: a video's sound
// stopped only with the view (Discord: Freedom).
func TestApPrevSweep(t *testing.T) {
	a := &App{}
	ps := a.apS()
	w := &apWeb{a: a, done: make(chan struct{})}
	pv := &apPrev{key: "ws\x00clip.mp4", kind: artKindVideo, web: w}
	ps.pv, ps.webs["file|"+pv.key] = pv, w

	ps.pvDrawn = true // drawn this frame: kept
	a.apPrevSweep()
	if ps.pv != pv || w.gone {
		t.Fatal("a preview on screen was dropped")
	}
	a.apPrevSweep() // the next frame did not draw it
	if ps.pv != nil || !w.gone || ps.webs["file|"+pv.key] != nil {
		t.Fatalf("pv=%v gone=%v", ps.pv, w.gone)
	}
}
