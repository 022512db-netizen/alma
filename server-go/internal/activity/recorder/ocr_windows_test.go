//go:build windows

package recorder

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// renderGDITextBitmap draws text onto a white BGRA bitmap using Windows GDI
// (Microsoft YaHei / Segoe UI) so Windows.Media.Ocr tests run against crisp,
// realistic desktop-rendered ASCII and CJK glyphs with zero external assets.
func renderGDITextBitmap(t *testing.T, w, h int, fontName string, fontHeight int32, lines []string) *bitmap {
	t.Helper()
	gdi32 := windows.NewLazySystemDLL("gdi32.dll")
	procCreateCompatibleDC := gdi32.NewProc("CreateCompatibleDC")
	procDeleteDC := gdi32.NewProc("DeleteDC")
	procCreateDIBSection := gdi32.NewProc("CreateDIBSection")
	procSelectObject := gdi32.NewProc("SelectObject")
	procDeleteObject := gdi32.NewProc("DeleteObject")
	procCreateFontW := gdi32.NewProc("CreateFontW")
	procSetTextColor := gdi32.NewProc("SetTextColor")
	procSetBkMode := gdi32.NewProc("SetBkMode")
	procTextOutW := gdi32.NewProc("TextOutW")

	type bitmapInfoHeader struct {
		Size          uint32
		Width         int32
		Height        int32
		Planes        uint16
		BitCount      uint16
		Compression   uint32
		SizeImage     uint32
		XPelsPerMeter int32
		YPelsPerMeter int32
		ClrUsed       uint32
		ClrImportant  uint32
	}
	type bitmapInfo struct {
		Header bitmapInfoHeader
		Colors [1]uint32
	}

	dc, _, _ := procCreateCompatibleDC.Call(0)
	if dc == 0 {
		t.Fatal("CreateCompatibleDC failed")
	}
	defer procDeleteDC.Call(dc)

	bi := bitmapInfo{
		Header: bitmapInfoHeader{
			Size:     uint32(unsafe.Sizeof(bitmapInfoHeader{})),
			Width:    int32(w),
			Height:   -int32(h), // top-down DIB
			Planes:   1,
			BitCount: 32,
		},
	}
	var bits uintptr
	hbmp, _, _ := procCreateDIBSection.Call(dc, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if hbmp == 0 || bits == 0 {
		t.Fatal("CreateDIBSection failed")
	}
	defer procDeleteObject.Call(hbmp)

	oldBmp, _, _ := procSelectObject.Call(dc, hbmp)
	defer procSelectObject.Call(dc, oldBmp)

	// Fill opaque white background.
	buf := unsafe.Slice((*byte)(ptrFromAddr(bits)), w*h*4)
	for i := range buf {
		buf[i] = 0xff
	}

	face, err := syscall.UTF16PtrFromString(fontName)
	if err != nil {
		t.Fatal(err)
	}
	const (
		fwNormal           = 400
		defaultCharset     = 1
		outDefaultPrecis   = 0
		clipDefaultPrecis  = 0
		antialiasedQuality = 4
		transparentBkMode  = 1
	)
	hfont, _, _ := procCreateFontW.Call(
		uintptr(uint32(-fontHeight)),
		0, 0, 0,
		fwNormal,
		0, 0, 0,
		defaultCharset,
		outDefaultPrecis,
		clipDefaultPrecis,
		antialiasedQuality,
		0,
		uintptr(unsafe.Pointer(face)),
	)
	if hfont == 0 {
		t.Fatal("CreateFontW failed")
	}
	defer procDeleteObject.Call(hfont)

	oldFont, _, _ := procSelectObject.Call(dc, hfont)
	defer procSelectObject.Call(dc, oldFont)

	procSetBkMode.Call(dc, transparentBkMode)
	procSetTextColor.Call(dc, 0x00000000) // black

	for i, line := range lines {
		u16, err := syscall.UTF16FromString(line)
		if err != nil {
			t.Fatal(err)
		}
		y := 30 + i*int(fontHeight+24)
		procTextOutW.Call(dc, 30, uintptr(y), uintptr(unsafe.Pointer(&u16[0])), uintptr(len(u16)-1))
	}

	pix := make([]byte, w*h*4)
	copy(pix, buf)
	// Ensure alpha channel is opaque 255 (GDI TextOut leaves alpha=0 on drawn pixels).
	for i := 3; i < len(pix); i += 4 {
		pix[i] = 0xff
	}
	return &bitmap{w: w, h: h, pix: pix}
}

func TestWinOCRInitAndRecognizeLive(t *testing.T) {
	var logs []string
	runner := newWinOcrRunner(func(format string, args ...any) {
		logs = append(logs, format)
	})
	defer runner.wait()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	sel, err := runner.Init(ctx, "en-US,zh-Hans,zh-Hant,ja")
	if errors.Is(err, errWinOCRUnavailable) {
		t.Skipf("Windows OCR language packs not installed on this host: %v", err)
	}
	if err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	t.Logf("Windows OCR selected=%q available=%v matched=%v skipped=%v", sel.Selected, sel.Available, sel.Matched, sel.Skipped)
	if sel.Selected == "" {
		t.Fatal("expected non-empty selected language")
	}

	// Render crisp ASCII text and verify both in-memory BGRA and JPEG file paths.
	bmp := renderGDITextBitmap(t, 900, 240, "Segoe UI", 42, []string{
		"HELLO ALMA 2026",
		"Windows Media OCR test",
	})

	text, err := runner.Recognize(ctx, bmp, "", "en-US,zh-Hans,zh-Hant,ja")
	if err != nil {
		t.Fatalf("Recognize(bitmap) failed: %v", err)
	}
	t.Logf("Recognize(bitmap) output:\n%s", text)
	upper := strings.ToUpper(text)
	if !strings.Contains(upper, "HELLO") || !strings.Contains(upper, "ALMA") || !strings.Contains(upper, "2026") {
		t.Fatalf("unexpected OCR output: %q", text)
	}

	// Save as JPEG and verify Recognize(nil, path) path too.
	jpegPath := filepath.Join(t.TempDir(), "sample.jpg")
	var jb bytes.Buffer
	if err := jpeg.Encode(&jb, bgraImage(bmp), &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(jpegPath, jb.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	textFromFile, err := runner.Recognize(ctx, nil, jpegPath, "en-US,zh-Hans,zh-Hant,ja")
	if err != nil {
		t.Fatalf("Recognize(file) failed: %v", err)
	}
	if !strings.Contains(strings.ToUpper(textFromFile), "ALMA") {
		t.Fatalf("unexpected file OCR output: %q", textFromFile)
	}

	// If Simplified Chinese pack is installed, verify mixed CJK+English recognition
	// has no spurious spaces between Chinese characters.
	if strings.HasPrefix(strings.ToLower(sel.Selected), "zh-hans") {
		cjkBmp := renderGDITextBitmap(t, 960, 240, "Microsoft YaHei", 42, []string{
			"活动记录器测试 Alma OCR",
			"窗口标题正常识别",
		})
		cjkText, err := runner.Recognize(ctx, cjkBmp, "", "en-US,zh-Hans,zh-Hant,ja")
		if err != nil {
			t.Fatalf("Recognize(CJK) failed: %v", err)
		}
		t.Logf("Recognize(CJK) output:\n%s", cjkText)
		if !strings.Contains(cjkText, "活动记录器") {
			t.Fatalf("CJK text missing unspaced phrase '活动记录器': %q", cjkText)
		}
		if !strings.Contains(strings.ToUpper(cjkText), "OCR") {
			t.Fatalf("CJK text missing 'OCR': %q", cjkText)
		}
	}

	// Blank solid image should return empty text with nil error.
	blank := image.NewNRGBA(image.Rect(0, 0, 320, 180))
	for y := 0; y < 180; y++ {
		for x := 0; x < 320; x++ {
			blank.SetNRGBA(x, y, color.NRGBA{240, 240, 240, 255})
		}
	}
	blankText, err := runner.Recognize(ctx, toBGRA(blank), "", "en-US,zh-Hans,zh-Hant,ja")
	if err != nil {
		t.Fatalf("Recognize(blank) failed: %v", err)
	}
	if strings.TrimSpace(blankText) != "" {
		t.Fatalf("Recognize(blank) = %q, want empty", blankText)
	}

	// Oversized image (> MaxImageDimension) should auto-downscale and still succeed.
	wideBmp := renderGDITextBitmap(t, 3000, 220, "Segoe UI", 48, []string{
		"WIDE SCREENSHOT ALMA 2026",
	})
	wideText, err := runner.Recognize(ctx, wideBmp, "", "en-US,zh-Hans,zh-Hant,ja")
	if err != nil {
		t.Fatalf("Recognize(wide) failed: %v", err)
	}
	t.Logf("Recognize(wide) output:\n%s", wideText)
	if !strings.Contains(strings.ToUpper(wideText), "ALMA") {
		t.Fatalf("unexpected wide OCR output: %q", wideText)
	}

	// Clean close rejects subsequent calls with errWinOCRClosed.
	runner.wait()
	if _, err := runner.Recognize(ctx, bmp, "", "en-US"); !errors.Is(err, errWinOCRClosed) {
		t.Fatalf("post-close err = %v, want errWinOCRClosed", err)
	}
}

func TestWinOCRRecorderEndToEndLive(t *testing.T) {
	bmp := renderGDITextBitmap(t, 960, 260, "Microsoft YaHei", 42, []string{
		"Alma Activity Recorder 2026",
		"活动记录器 Windows OCR",
	})
	var jb bytes.Buffer
	if err := jpeg.Encode(&jb, bgraImage(bmp), &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	shotBytes := jb.Bytes()

	h := newHarness(t, func(c *jsonx.Object) {
		c.Set("enableOcr", true)
		c.Set("ocrLanguages", []any{"en-US", "zh-Hans", "zh-Hant", "ja"})
		c.Set("ocrEveryN", 1.0)
	}, func(o *Options) {
		o.GOOS = "windows"
		o.HostShot = func(context.Context, int, float64) ([]byte, error) {
			return shotBytes, nil
		}
		o.FocusWindowPoll = func(context.Context) (string, string, error) {
			return "Code", "ocr_windows.go — alma", nil
		}
	})
	h.r.Start()
	h.settle()

	if h.logged("Windows OCR unavailable") {
		t.Skipf("Windows OCR unavailable on this host: %v", h.logs)
	}
	if !h.logged("[ActivityRecorder] Windows OCR ready:") {
		t.Fatalf("missing Windows OCR ready log: %v", h.logs)
	}

	h.clock.advance(500 * time.Millisecond)
	h.settle()

	snaps := h.rows(`SELECT app_name, window_title FROM activity_snapshots`)
	if len(snaps) != 1 || snaps[0] != "Code|ocr_windows.go — alma" {
		t.Fatalf("snapshots = %v", snaps)
	}
	frames := h.rows(`SELECT text FROM activity_ocr_frames`)
	if len(frames) != 1 {
		t.Fatalf("ocr frames = %v (logs: %v)", frames, h.logs)
	}
	t.Logf("End-to-end Windows OCR frame:\n%s", frames[0])
	upper := strings.ToUpper(frames[0])
	if !strings.Contains(upper, "RECORDER") || !strings.Contains(upper, "2026") || !strings.Contains(upper, "OCR") {
		t.Fatalf("unexpected end-to-end OCR frame: %q", frames[0])
	}
	if h.logged("using zh-Hans") && !strings.Contains(frames[0], "活动记录器") {
		t.Fatalf("expected unspaced Chinese text in end-to-end OCR frame: %q", frames[0])
	}
}
