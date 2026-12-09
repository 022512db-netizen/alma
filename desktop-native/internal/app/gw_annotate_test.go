package app

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// gwAnnoTestLightbox is the Lightbox window in annotate mode on a 400×300
// picture of a thread's image, with no server: the picture is cached.
func gwAnnoTestLightbox(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 400, 300))
	for y := 0; y < 300; y++ {
		for x := 0; x < 400; x++ {
			img.Set(x, y, color.RGBA{uint8(x / 2), uint8(y / 2), 160, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	src, err := ui.DecodeImage(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	a := New()
	u := "https://example.invalid/bunny.png"
	w, h := ui.ImageSize(src)
	a.gw().full[u] = &gwPic{src: src, data: buf.Bytes(), w: w, h: h}
	lb := &a.gw().lb
	lb.images = []api.GwImage{{ID: "img1", ThreadID: "t1", URL: u, MediaType: "image/png"}}
	lb.annotate = true
	tt := ui.NewTester(a.gwLightboxView, 1000, 700)
	tt.Frame()
	if lb.anno == nil {
		t.Fatal("annotate mode did not open")
	}
	return a, tt
}

func gwAnnoSettle(tt *ui.Tester) {
	for i := 0; i < 6; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
}

// gwAnnoCanvasRect is where the test picture is drawn, read off the
// window's middle row and a column at its left edge, clear of the notes
// and marks: its pixels have a blue of 160 (the
// window around it is black).
func gwAnnoCanvasRect(img *image.RGBA) image.Rectangle {
	b := img.Bounds()
	pic := func(x, y int) bool { c := img.RGBAAt(x, y); return c.B >= 150 && c.B <= 170 }
	mx, my := (b.Min.X+b.Max.X)/2, (b.Min.Y+b.Max.Y)/2
	r := image.Rectangle{Min: image.Pt(mx, my), Max: image.Pt(mx, my)}
	for r.Min.X > b.Min.X && pic(r.Min.X-1, my) {
		r.Min.X--
	}
	for r.Max.X < b.Max.X && pic(r.Max.X, my) {
		r.Max.X++
	}
	cx := r.Min.X + 4
	for r.Min.Y > b.Min.Y && pic(cx, r.Min.Y-1) {
		r.Min.Y--
	}
	for r.Max.Y < b.Max.Y && pic(cx, r.Max.Y) {
		r.Max.Y++
	}
	return r
}

// gwAnnoLasso draws a freehand loop with the brush around (cx, cy).
func gwAnnoLasso(tt *ui.Tester, cx, cy float32) {
	tt.Press(cx-80, cy)
	for _, d := range [][2]float32{{-60, -50}, {0, -70}, {60, -50}, {80, 0}, {60, 50}, {0, 70}, {-60, 50}, {-78, 4}} {
		tt.Move(cx+d[0], cy+d[1])
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	tt.Release(cx-78, cy+4)
	gwAnnoSettle(tt)
}

// The note under a mark takes typing: right after drawing it, and after
// clicking back into it once the focus has gone elsewhere (X: @gpt666666,
// "标注后，修改文本无法 focus"). A press on the note went to the canvas
// under it, which started a mark there and took the focus back.
func TestGwAnnoChipTakesTyping(t *testing.T) {
	a, tt := gwAnnoTestLightbox(t)
	an := a.gw().lb.anno
	placeholder := i18n.T("chat.imageAnnotate.regionPlaceholder", "What to change here?")
	hint, ok := tt.Find(i18n.T("chat.imageAnnotate.canvasHint", "Draw the spots to change — a note box appears at each; write what to change."))
	if !ok {
		t.Fatalf("no canvas hint: %v", tt.Texts())
	}
	cx := hint.X + hint.W/2

	// One mark: its note has the focus as it appears.
	gwAnnoLasso(tt, cx-150, 180)
	if len(an.regions) != 1 {
		t.Fatalf("regions after the lasso: %d", len(an.regions))
	}
	tt.Type("眼睛")
	gwAnnoSettle(tt)
	if got := an.regions[0].label; got != "眼睛" {
		t.Fatalf("label after typing %q", got)
	}

	// A press on the image elsewhere takes the focus to the canvas (and
	// makes no mark); clicking the note again goes back to typing.
	tt.ClickAt(cx+250, 120)
	gwAnnoSettle(tt)
	if len(an.regions) != 1 {
		t.Fatalf("a click made a mark: %d", len(an.regions))
	}
	tt.Type("x") // the canvas has the keyboard: no note takes it
	gwAnnoSettle(tt)
	if got := an.regions[0].label; got != "眼睛" {
		t.Fatalf("typing after a click on the image went to the note: %q", got)
	}
	chips := tt.FindAll(placeholder)
	if len(chips) != 1 {
		t.Fatalf("notes: %v", chips)
	}
	tt.ClickAt(chips[0].X+chips[0].W-10, chips[0].Y+chips[0].H/2)
	gwAnnoSettle(tt)
	if len(an.regions) != 1 {
		t.Fatalf("a click on the note made a mark: %d regions", len(an.regions))
	}
	tt.Type("改大一点")
	gwAnnoSettle(tt)
	if got := an.regions[0].label; got != "眼睛改大一点" {
		t.Fatalf("label after clicking back in %q", got)
	}

	// A second mark, then back to the first through an input method.
	gwAnnoLasso(tt, cx+150, 180)
	if len(an.regions) != 2 {
		t.Fatalf("regions after the second lasso: %d", len(an.regions))
	}
	tt.Type("耳朵")
	gwAnnoSettle(tt)
	if got := an.regions[1].label; got != "耳朵" {
		t.Fatalf("second label %q", got)
	}
	chips = tt.FindAll(placeholder)
	if len(chips) != 2 {
		t.Fatalf("notes: %v", chips)
	}
	first := chips[0]
	if chips[1].X < first.X {
		first = chips[1]
	}
	tt.ClickAt(first.X+first.W-10, first.Y+first.H/2)
	gwAnnoSettle(tt)
	tt.Compose("de", 2)
	tt.Type("的")
	gwAnnoSettle(tt)
	if got := an.regions[0].label; got != "眼睛改大一点的" {
		t.Fatalf("first label after composing %q", got)
	}
	if got := an.regions[1].label; got != "耳朵" {
		t.Fatalf("second label changed to %q", got)
	}

	// With the select tool and the mark selected, Backspace and ⌘Z in its
	// note edit the text: the mark stays.
	an.tool = "select"
	an.sel = an.regions[0].id
	tt.Frame()
	tt.Key(0, ui.KeyBackspace)
	gwAnnoSettle(tt)
	if len(an.regions) != 2 {
		t.Fatalf("Backspace in a note removed a mark: %d", len(an.regions))
	}
	if got := an.regions[0].label; got != "眼睛改大一点" {
		t.Fatalf("Backspace in the note: %q", got)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	gwAnnoSettle(tt)
	if len(an.regions) != 2 {
		t.Fatalf("⌘Z in a note undid a mark: %d", len(an.regions))
	}

	// The note's caret sits after its text, inside the pill (where an
	// input method's candidates open), and the selected mark's badge has no
	// white bar beside its number: the selection box was drawn over the
	// badge, its edge a "▌" that read as a caret on it.
	tt.Advance(16 * time.Millisecond)
	tt.Frame()
	notes := tt.FindAll(placeholder) // the notes' inputs, labeled with it
	if len(notes) != 2 {
		t.Fatalf("notes: %v", notes)
	}
	note := notes[0]
	if notes[1].X < note.X {
		note = notes[1]
	}
	caret, active := tt.TextCaret()
	if !active {
		t.Fatal("no text caret with the note focused")
	}
	// Inside the note's input, past its seven characters.
	if caret.X < note.X+60 || caret.X+caret.W > note.X+note.W || caret.Y < note.Y-2 || caret.Y+caret.H > note.Y+note.H+2 {
		t.Fatalf("caret %v is not after the text in the note %v", caret, note)
	}
	// The caret drawn is where the input method is told it is: over a
	// blink, the pixels at its rect change (the caret is the accent
	// colour, on or off) and nothing in the pill around it does.
	before := tt.Image()
	blinked := false
	for i := 0; i < 4 && !blinked; i++ {
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		img := tt.Image()
		for y := int(caret.Y); y < int(caret.Y+caret.H); y++ {
			for x := int(caret.X); x <= int(caret.X+caret.W); x++ {
				if img.RGBAAt(x, y) != before.RGBAAt(x, y) {
					blinked = true
				}
			}
		}
	}
	if !blinked {
		t.Fatalf("no caret blinking at %v", caret)
	}
	cv := gwAnnoCanvasRect(tt.Image())
	if cv.Dx() < 700 || cv.Dy() < 500 {
		t.Fatalf("picture not found: %v", cv)
	}
	k := cv.Dx()
	br := an.badge()
	a0 := an.regions[0].anchor()
	scale := float32(k) / an.cw
	bx := min(max(a0[0]*an.cw, br), an.cw-br)*scale + float32(cv.Min.X)
	by := min(max(a0[1]*an.ch, br), an.ch-br)*scale + float32(cv.Min.Y)
	if caret.Y < by+br*scale && caret.X < bx+br*scale {
		t.Fatalf("caret %v is on the badge at (%v, %v)", caret, bx, by)
	}
	img := tt.Image()
	for y := by - 0.5*br*scale; y <= by+0.5*br*scale; y++ {
		for x := bx - 0.9*br*scale; x <= bx-0.45*br*scale; x++ {
			c := img.RGBAAt(int(x), int(y))
			if c.R > 200 && c.G > 200 && c.B > 200 {
				t.Fatalf("white at (%v, %v) on badge 1 left of its number (badge at %v, %v, radius %v)", x, y, bx, by, br*scale)
			}
		}
	}

	if dir := os.Getenv("ALMA_E2E_SHOTS"); dir != "" {
		// Shot with the caret on: the brighter of two frames a blink apart.
		shot := tt.Image()
		lum := func(img *image.RGBA) int {
			c := img.RGBAAt(int(caret.X), int(caret.Y+caret.H/2))
			return int(c.R) + int(c.G) + int(c.B)
		}
		tt.Advance(530 * time.Millisecond)
		tt.Frame()
		if next := tt.Image(); lum(next) > lum(shot) {
			shot = next
		}
		var out bytes.Buffer
		if err := png.Encode(&out, shot); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(dir+"/gw-anno-chip-typed.png", out.Bytes(), 0o644)
	}
}
