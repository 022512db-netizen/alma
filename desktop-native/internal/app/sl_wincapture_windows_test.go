//go:build windows

package app

import "testing"

func TestSlwToRGBA(t *testing.T) {
	src := []byte{1, 2, 3, 0, 10, 20, 30, 7}
	dst := make([]byte, len(src))
	slwToRGBA(dst, src)
	want := []byte{3, 2, 1, 255, 30, 20, 10, 255}
	if string(dst) != string(want) {
		t.Fatalf("got %v, want %v", dst, want)
	}
}

func TestSlwSame(t *testing.T) {
	a := make([]byte, 4*13)
	b := make([]byte, 4*13)
	if !slwSame(a, b) {
		t.Fatal("equal grabs differ")
	}
	b[len(b)-1] = 1
	if slwSame(a, b) {
		t.Fatal("tail change missed")
	}
	b[len(b)-1], b[3] = 0, 1
	if slwSame(a, b) {
		t.Fatal("word change missed")
	}
}
