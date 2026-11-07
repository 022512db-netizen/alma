//go:build darwin || windows || linux

package herdr

import (
	"errors"
	"runtime"
	"testing"
)

func rtcIsRed(r, g, b uint8) bool  { return r > 200 && g < 70 && b < 70 }
func rtcIsBlue(r, g, b uint8) bool { return b > 200 && r < 70 && g < 70 }

// The platform's decoder (VideoToolbox, Media Foundation, libavcodec)
// turns the fake encoder's keyframes into frames of the right colours.
func TestRTCDecoderDecodes(t *testing.T) {
	if !RTCVideoSupported() {
		if runtime.GOOS == "linux" {
			t.Skip("no libavcodec on this machine: the screens keep the JPEG stills")
		}
		t.Fatal("the platform's H.264 decoder did not load")
	}
	dec, err := rtcNewDecoder()
	if err != nil {
		t.Fatal(err)
	}
	defer dec.Close()
	frames := newRTCFrames()
	// A slice with no parameter sets yet waits for a keyframe.
	idr := rtcTestIDR(128, 96, RTCFakeRed[0], RTCFakeRed[1], RTCFakeRed[2], 0)
	var u rtcAU
	u.split(idr)
	sliceOnly := append([]byte{0, 0, 0, 1}, u.avcc[4:]...)
	if err := dec.Decode(sliceOnly, frames); !errors.Is(err, errRTCNeedKey) {
		t.Fatalf("slice before SPS: %v", err)
	}
	if frames.count() != 0 {
		t.Fatal("a frame from a slice without parameter sets")
	}
	check := func(name string, w int, au []byte, want func(r, g, b uint8) bool, seq uint64) {
		t.Helper()
		if err := dec.Decode(au, frames); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		img, n := frames.take()
		if img == nil || n != seq {
			t.Fatalf("%s: frame %v seq %d", name, img, n)
		}
		if img.Rect.Dx() != w || img.Rect.Dy() != 96 {
			t.Fatalf("%s: size %v", name, img.Rect)
		}
		for _, p := range [][2]int{{0, 0}, {w - 1, 95}, {w / 2, 48}} {
			o := img.PixOffset(p[0], p[1])
			r, g, b, a := img.Pix[o], img.Pix[o+1], img.Pix[o+2], img.Pix[o+3]
			if !want(r, g, b) || a != 255 {
				t.Fatalf("%s: pixel %v = %d,%d,%d,%d", name, p, r, g, b, a)
			}
		}
	}
	check("red", 128, idr, rtcIsRed, 1)
	blue := rtcTestIDR(128, 96, RTCFakeBlue[0], RTCFakeBlue[1], RTCFakeBlue[2], 1)
	check("blue", 128, blue, rtcIsBlue, 2)
	// New parameter sets (a new size) make a new session.
	check("bigger", 160, rtcTestIDR(160, 96, RTCFakeRed[0], RTCFakeRed[1], RTCFakeRed[2], 0), rtcIsRed, 3)
	// Steady state: Go-side allocations per decoded frame.
	big := rtcTestIDR(160, 96, RTCFakeBlue[0], RTCFakeBlue[1], RTCFakeBlue[2], 1)
	n := testing.AllocsPerRun(20, func() {
		if err := dec.Decode(big, frames); err != nil {
			t.Fatal(err)
		}
		frames.take()
	})
	t.Logf("%s: %v allocations a frame", runtime.GOOS, n)
	// Windows and Linux make 2–4 (the variadic calls); macOS ~14, most of
	// them in purego's reflect-based VideoToolbox output callback.
	if n > 16 {
		t.Fatalf("%v allocations a frame", n)
	}
}

func TestRTCYUVToRGBA(t *testing.T) {
	f := newRTCFrames()
	y, uv := make([]byte, 4*2), make([]byte, 4)
	for i := range y {
		y[i] = RTCFakeRed[0]
	}
	uv[0], uv[1], uv[2], uv[3] = RTCFakeRed[1], RTCFakeRed[2], RTCFakeRed[1], RTCFakeRed[2]
	dst := f.back(4, 2)
	rtcYUVToRGBA(dst, &rtcYUV420{y: y, u: uv, v: uv[1:], yStride: 4, uvStride: 4, uvStep: 2, w: 4, h: 2})
	if !rtcIsRed(dst.Pix[0], dst.Pix[1], dst.Pix[2]) || dst.Pix[3] != 255 {
		t.Fatalf("NV12 red: %v", dst.Pix[:4])
	}
}
