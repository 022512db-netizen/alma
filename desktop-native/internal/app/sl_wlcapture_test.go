package app

import "testing"

func TestSlwlWireCodecRoundtrip(t *testing.T) {
	var payload []byte
	payload = wlAppendU32(payload, 42)
	payload = wlAppendStr(payload, "zwlr_screencopy_manager_v1")
	payload = wlAppendU32(payload, 3)
	payload = wlAppendI32(payload, -7)

	wire := wlEncodeMsg(9, wlRegistryEvGlobal, payload)
	if len(wire)%4 != 0 {
		t.Fatalf("wire length not 4-byte aligned: %d", len(wire))
	}
	// Incomplete buffer returns ok=false with no error.
	if _, _, ok, err := wlDecodeMsg(wire[:len(wire)-1]); ok || err != nil {
		t.Fatalf("expected incomplete ok=false err=nil, got ok=%v err=%v", ok, err)
	}
	msg, consumed, ok, err := wlDecodeMsg(append(wire, 1, 2, 3))
	if !ok || err != nil || consumed != len(wire) {
		t.Fatalf("decode failed: ok=%v err=%v consumed=%d want=%d", ok, err, consumed, len(wire))
	}
	if msg.obj != 9 || msg.opcode != wlRegistryEvGlobal {
		t.Fatalf("header mismatch: obj=%d op=%d", msg.obj, msg.opcode)
	}
	u1, off, ok := wlReadU32(msg.payload, 0)
	if !ok || u1 != 42 {
		t.Fatalf("u1=%d ok=%v", u1, ok)
	}
	s, off, ok := wlReadStr(msg.payload, off)
	if !ok || s != "zwlr_screencopy_manager_v1" {
		t.Fatalf("s=%q ok=%v", s, ok)
	}
	u2, off, ok := wlReadU32(msg.payload, off)
	if !ok || u2 != 3 {
		t.Fatalf("u2=%d ok=%v", u2, ok)
	}
	i1, _, ok := wlReadI32(msg.payload, off)
	if !ok || i1 != -7 {
		t.Fatalf("i1=%d ok=%v", i1, ok)
	}
}

func TestSlwlBlitToRGBAConversionAndYInvert(t *testing.T) {
	// 2x2 XRGB8888 (LE memory: B, G, R, X) with extra 4-byte row padding (stride=12).
	src := []byte{
		// Row 0: (R=10,G=20,B=30), (R=40,G=50,B=60), pad
		30, 20, 10, 0, 60, 50, 40, 0, 99, 99, 99, 99,
		// Row 1: (R=70,G=80,B=90), (R=200,G=150,B=100), pad
		90, 80, 70, 0, 100, 150, 200, 0, 88, 88, 88, 88,
	}
	dst := make([]byte, 2*2*4)
	if !slwlBlitToRGBA(dst, 2, 2, src, 2, 2, 12, wlShmFormatXRGB8888, false) {
		t.Fatal("blit failed")
	}
	want := []byte{
		10, 20, 30, 255, 40, 50, 60, 255,
		70, 80, 90, 255, 200, 150, 100, 255,
	}
	if !slwlSameBytes(dst, want) {
		t.Fatalf("normal blit mismatch: got %v want %v", dst, want)
	}

	// Vertical flip swaps row 0 and row 1.
	if !slwlBlitToRGBA(dst, 2, 2, src, 2, 2, 12, wlShmFormatXRGB8888, true) {
		t.Fatal("y-invert blit failed")
	}
	wantInv := []byte{
		70, 80, 90, 255, 200, 150, 100, 255,
		10, 20, 30, 255, 40, 50, 60, 255,
	}
	if !slwlSameBytes(dst, wantInv) {
		t.Fatalf("y-invert mismatch: got %v want %v", dst, wantInv)
	}

	// ABGR8888 (LE memory: R, G, B, A).
	abgr := []byte{11, 22, 33, 5, 44, 55, 66, 7}
	dst2 := make([]byte, 2*1*4)
	if !slwlBlitToRGBA(dst2, 2, 1, abgr, 2, 1, 8, wlShmFormatABGR8888, false) {
		t.Fatal("abgr blit failed")
	}
	wantABGR := []byte{11, 22, 33, 255, 44, 55, 66, 255}
	if !slwlSameBytes(dst2, wantABGR) {
		t.Fatalf("abgr mismatch: got %v want %v", dst2, wantABGR)
	}
}

func TestSlwlBlitToRGBADownscale(t *testing.T) {
	// Uniform 4x4 XRGB8888 color downscaled to 2x2 must preserve exact color and opaque alpha.
	src := make([]byte, 4*4*4)
	for i := 0; i < len(src); i += 4 {
		src[i], src[i+1], src[i+2], src[i+3] = 25, 128, 240, 0
	}
	dst := make([]byte, 2*2*4)
	if !slwlBlitToRGBA(dst, 2, 2, src, 4, 4, 16, wlShmFormatXRGB8888, false) {
		t.Fatal("downscale failed")
	}
	for i := 0; i < len(dst); i += 4 {
		if dst[i] != 240 || dst[i+1] != 128 || dst[i+2] != 25 || dst[i+3] != 255 {
			t.Fatalf("pixel %d mismatch: %v", i/4, dst[i:i+4])
		}
	}
}

// TestSlwlBlitBandsMatchOneCore: the picture scaled in bands on several
// cores is byte for byte the one scaled in one pass.
func TestSlwlBlitBandsMatchOneCore(t *testing.T) {
	const sw, sh, dw, dh = 1280, 720, 852, 480
	src := make([]byte, sw*sh*4)
	for i := range src {
		src[i] = byte(i*7 + i/4093)
	}
	for _, f := range []uint32{wlShmFormatXRGB8888, wlShmFormatXBGR8888} {
		for _, inv := range []bool{false, true} {
			for _, size := range [][2]int{{dw, dh}, {sw, sh}} {
				w, h := size[0], size[1]
				banded := make([]byte, w*h*4)
				if !slwlBlitToRGBA(banded, w, h, src, sw, sh, sw*4, f, inv) {
					t.Fatalf("blit %dx%d failed", w, h)
				}
				one := make([]byte, w*h*4)
				slwlBlitRows(one, w, h, src, sw, sh, sw*4, f, inv, 0, h)
				for i := range one {
					if one[i] != banded[i] {
						t.Fatalf("format %x invert %v %dx%d: byte %d differs", f, inv, w, h, i)
					}
				}
			}
		}
	}
}
