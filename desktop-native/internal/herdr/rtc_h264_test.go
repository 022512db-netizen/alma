package herdr

import (
	"bytes"
	"image"
	"testing"
)

func TestRTCSplitAccessUnit(t *testing.T) {
	au := append([]byte{0, 0, 0, 1, 0x09, 0xf0}, rtcTestIDR(32, 32, 81, 90, 240, 0)...)
	var u rtcAU
	u.split(au)
	if len(u.sps) == 0 || u.sps[0] != 0x67 || len(u.pps) == 0 || u.pps[0] != 0x68 || !u.key {
		t.Fatalf("split: sps %x pps %x key %v", u.sps, u.pps, u.key)
	}
	n := int(u.avcc[0])<<24 | int(u.avcc[1])<<16 | int(u.avcc[2])<<8 | int(u.avcc[3])
	if n != len(u.avcc)-4 || u.avcc[4] != 0x65 {
		t.Fatalf("avcc length %d of %d, header %x", n, len(u.avcc)-4, u.avcc[4])
	}
	// Three-byte start codes too, and the buffer is reused.
	before := &u.avcc[:1][0]
	u.split(bytes.ReplaceAll(au, []byte{0, 0, 0, 1}, []byte{0, 0, 1}))
	if !u.key || &u.avcc[:1][0] != before {
		t.Fatal("three-byte start codes or reuse")
	}
	if !rtcSameParams(u.sps, u.pps, append([]byte(nil), u.sps...), append([]byte(nil), u.pps...)) {
		t.Fatal("same params")
	}
}

func TestRTCFramesTripleBuffer(t *testing.T) {
	f := newRTCFrames()
	if img, _ := f.take(); img != nil {
		t.Fatal("a frame before any")
	}
	a := f.back(4, 2)
	a.Pix[0] = 1
	f.publish()
	shown, seq := f.take()
	if shown != a || seq != 1 {
		t.Fatalf("take %p %d", shown, seq)
	}
	// While one is shown, two more come: the newest wins, the shown one
	// is never written.
	b := f.back(4, 2)
	f.publish()
	c := f.back(4, 2)
	if b == a || c == a || c == b {
		t.Fatal("a buffer in use was handed out")
	}
	f.publish()
	if img, seq := f.take(); img != c || seq != 3 {
		t.Fatalf("newest %p %d", img, seq)
	}
	// No new frame: the same one again.
	if img, seq := f.take(); img != c || seq != 3 {
		t.Fatal("repeat take")
	}
	// Steady state allocates nothing.
	if n := testing.AllocsPerRun(100, func() {
		f.back(4, 2)
		f.publish()
		f.take()
	}); n != 0 {
		t.Fatalf("%v allocations a frame", n)
	}
	if img := f.back(8, 8); img.Rect != image.Rect(0, 0, 8, 8) {
		t.Fatal("resize")
	}
}
