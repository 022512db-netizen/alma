package herdr

import "testing"

func TestSlVDFrontToMove(t *testing.T) {
	vd := slCGRect{-1170, 0, 1170, 2532}
	main := func(id uint32, w, h float64) slVDWindow {
		return slVDWindow{pid: 9, id: id, bounds: slCGRect{100, 100, w, h}}
	}
	// Front to back: a small panel, then a real window.
	w, ok := slVDFrontToMove([]slVDWindow{main(1, 200, 80), main(2, 1200, 800), main(3, 900, 600)}, vd)
	if !ok || w.id != 2 {
		t.Fatalf("got %v %v, want window 2", w, ok)
	}
	// One on the display already: nothing moves.
	on := slVDWindow{pid: 4, id: 5, bounds: slCGRect{-1000, 100, 600, 800}}
	if _, ok := slVDFrontToMove([]slVDWindow{main(2, 1200, 800), on}, vd); ok {
		t.Fatal("moved a window though one is on the display")
	}
	if _, ok := slVDFrontToMove(nil, vd); ok {
		t.Fatal("moved a window out of none")
	}
}
