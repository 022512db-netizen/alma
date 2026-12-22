package vt

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
)

var testScreen = func() screen { return screen{cols: 80, rows: 24, cellW: 10, cellH: 20} }

// run feeds the chunks to a filter and returns what it let through.
func run(t *testing.T, chunks ...string) string {
	t.Helper()
	var g graphics
	var out bytes.Buffer
	for _, c := range chunks {
		g.write([]byte(c), testScreen, func(p []byte) { out.Write(p) })
	}
	return out.String()
}

// splits feeds s whole and a byte at a time, and checks both come out the
// same.
func splits(t *testing.T, s string) string {
	t.Helper()
	whole := run(t, s)
	var bytesAt []string
	for i := range len(s) {
		bytesAt = append(bytesAt, s[i:i+1])
	}
	if got := run(t, bytesAt...); got != whole {
		t.Fatalf("byte at a time:\n%q\nwhole:\n%q", got, whole)
	}
	return whole
}

func TestGraphicsPassesOtherOutput(t *testing.T) {
	for _, s := range []string{
		"plain text\r\n",
		"\x1b[1;31mred\x1b[0m",
		"\x1b]0;title\x07",
		"\x1b]133;A\x1b\\",
		"\x1b]1337;SetMark\x07",
		"\x1b]1337;CurrentDir=/tmp\x07",
		"\x1bP+q544e\x1b\\",    // XTGETTCAP
		"\x1bP$qm\x1b\\",       // DECRQSS
		"\x1bP1000p\x1b\\",     // tmux-ish DCS
		"\x1b_Ga=q,i=1;\x1b\\", // Kitty itself
		"\x1b\x1b[A",
	} {
		if got := splits(t, s); got != s {
			t.Errorf("%q came out as %q", s, got)
		}
	}
}

// kittyImage decodes the Kitty graphics commands in s: the keys of the
// first and the pixels of all, and what is left around them.
func kittyImage(t *testing.T, s string) (keys map[string]string, pix []byte, rest string) {
	t.Helper()
	var b64 strings.Builder
	for {
		i := strings.Index(s, "\x1b_G")
		if i < 0 {
			rest += s
			break
		}
		rest += s[:i]
		end := strings.Index(s[i:], "\x1b\\")
		if end < 0 {
			t.Fatalf("unterminated kitty command in %q", s)
		}
		cmd := s[i+3 : i+end]
		s = s[i+end+2:]
		ctl, data, _ := strings.Cut(cmd, ";")
		if keys == nil {
			keys = map[string]string{}
			for _, kv := range strings.Split(ctl, ",") {
				k, v, _ := strings.Cut(kv, "=")
				keys[k] = v
			}
		}
		b64.WriteString(data)
	}
	if keys == nil {
		return nil, nil, rest
	}
	pix, err := base64.StdEncoding.DecodeString(b64.String())
	if err != nil {
		t.Fatal(err)
	}
	return keys, pix, rest
}

func TestSixelBecomesKitty(t *testing.T) {
	// 2×12: register 1 is red, the first band all set, the second only the
	// left column's top pixel.
	six := "\x1bPq\"1;1;2;12#1;2;100;0;0#1~~-@\x1b\\"
	out := splits(t, "a"+six+"b")
	keys, pix, rest := kittyImage(t, out)
	if keys == nil {
		t.Fatalf("no image in %q", out)
	}
	if keys["a"] != "T" || keys["f"] != "32" || keys["s"] != "2" || keys["v"] != "12" || keys["C"] != "1" || keys["q"] != "2" {
		t.Errorf("keys %v", keys)
	}
	if len(pix) != 2*12*4 {
		t.Fatalf("%d bytes of pixels", len(pix))
	}
	px := func(x, y int) []byte { return pix[(y*2+x)*4 : (y*2+x)*4+4] }
	if !bytes.Equal(px(1, 5), []byte{255, 0, 0, 255}) || !bytes.Equal(px(0, 6), []byte{255, 0, 0, 255}) {
		t.Errorf("set pixels %v %v", px(1, 5), px(0, 6))
	}
	if px(1, 6)[3] != 0 || px(0, 11)[3] != 0 {
		t.Errorf("unset pixels are not transparent")
	}
	// 12 rows of 20-pixel cells take one: no row down.
	if rest != "ab" {
		t.Errorf("around it: %q", rest)
	}
}

func TestSixelCursorGoesToLastRow(t *testing.T) {
	// 54 pixels high: three rows of 20.
	var b strings.Builder
	b.WriteString("\x1bP0;1q#0;2;0;100;0")
	for i := range 9 {
		if i > 0 {
			b.WriteString("-")
		}
		b.WriteString("!4~")
	}
	b.WriteString("\x1b\\")
	keys, _, rest := kittyImage(t, run(t, b.String()))
	if keys["s"] != "4" || keys["v"] != "54" {
		t.Errorf("size %sx%s", keys["s"], keys["v"])
	}
	if rest != "\x1bD\x1bD" {
		t.Errorf("after it: %q", rest)
	}
}

func TestSixelThenAnotherSequence(t *testing.T) {
	// An image some programs end with no ST, by the next sequence.
	keys, _, rest := kittyImage(t, run(t, "\x1bPq~\x1b[0m"))
	if keys == nil || rest != "\x1b[0m" {
		t.Errorf("keys %v rest %q", keys, rest)
	}
	// CAN cancels it.
	if out := run(t, "\x1bPq~~\x18x"); out != "x" {
		t.Errorf("cancelled: %q", out)
	}
}

func TestSixelHLS(t *testing.T) {
	for _, c := range []struct {
		h, l, s int
		want    [3]byte
	}{
		{0, 50, 100, [3]byte{0, 0, 255}},
		{120, 50, 100, [3]byte{255, 0, 0}},
		{240, 50, 100, [3]byte{0, 255, 0}},
		{0, 100, 0, [3]byte{255, 255, 255}},
	} {
		got := hls(c.h, c.l, c.s)
		if [3]byte(got[:3]) != c.want {
			t.Errorf("hls(%d,%d,%d) = %v, want %v", c.h, c.l, c.s, got, c.want)
		}
	}
}

func TestSixelTooBigIsDropped(t *testing.T) {
	out := run(t, "\x1bPq\"1;1;16384;16384~\x1b\\")
	if keys, _, _ := kittyImage(t, out); keys != nil {
		t.Errorf("image of %sx%s", keys["s"], keys["v"])
	}
}

func testPNG(t *testing.T, w, h int) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.NRGBA{0, 0, 255, 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

func TestITermFileBecomesKitty(t *testing.T) {
	data := testPNG(t, 30, 15)
	for _, end := range []string{"\x07", "\x1b\\"} {
		out := splits(t, "x\x1b]1337;File=name=YS5wbmc=;size=1;inline=1:"+data+end+"y")
		keys, pix, rest := kittyImage(t, out)
		if keys == nil {
			t.Fatalf("no image in %q", out)
		}
		if keys["s"] != "30" || keys["v"] != "15" || keys["C"] != "" || len(pix) != 30*15*4 {
			t.Errorf("keys %v, %d bytes", keys, len(pix))
		}
		if !bytes.Equal(pix[:4], []byte{0, 0, 255, 255}) {
			t.Errorf("pixel %v", pix[:4])
		}
		if rest != "xy" {
			t.Errorf("around it: %q", rest)
		}
	}
}

func TestITermFileNotInlineIsDropped(t *testing.T) {
	if out := run(t, "\x1b]1337;File=name=eA==:"+testPNG(t, 2, 2)+"\x07z"); out != "z" {
		t.Errorf("%q", out)
	}
}

func TestITermMultipart(t *testing.T) {
	data := testPNG(t, 8, 8)
	s := "\x1b]1337;MultipartFile=inline=1;width=4\x07"
	for i := 0; i < len(data); i += 10 {
		s += "\x1b]1337;FilePart=" + data[i:min(i+10, len(data))] + "\x07"
	}
	s += "\x1b]1337;FileEnd\x07"
	keys, _, rest := kittyImage(t, splits(t, s))
	// 4 cells of 10 pixels.
	if keys["s"] != "40" || keys["v"] != "40" || rest != "" {
		t.Errorf("keys %v rest %q", keys, rest)
	}
}

func TestITermFileSize(t *testing.T) {
	scr := testScreen()
	for _, c := range []struct {
		w, h   string
		keep   bool
		iw, ih int
		ww, wh int
	}{
		{"", "", true, 100, 50, 100, 50},
		{"auto", "auto", true, 1600, 800, 800, 400}, // fit to 80 cells of 10
		{"10", "", true, 100, 50, 100, 50},
		{"", "5", true, 100, 50, 200, 100},
		{"50px", "", true, 100, 50, 50, 25},
		{"50%", "", true, 100, 50, 400, 200},
		{"10", "10", true, 100, 50, 100, 50}, // fit in 100×200
		{"10", "10", false, 100, 50, 100, 200},
	} {
		w, h := fileSize(&itermFile{width: c.w, height: c.h, keepAspect: c.keep}, c.iw, c.ih, scr)
		if w != c.ww || h != c.wh {
			t.Errorf("%+v: %dx%d", c, w, h)
		}
	}
}

func TestKittyChunks(t *testing.T) {
	var cmds []string
	kitty(func(p []byte) { cmds = append(cmds, string(p)) }, make([]byte, 6000), 50, 30, "")
	// 8000 bytes of base64: two commands, the first with the keys.
	if len(cmds) != 2 || !strings.HasPrefix(cmds[0], "\x1b_Ga=T,f=32,q=2,s=50,v=30,m=1;") || !strings.HasPrefix(cmds[1], "\x1b_Gm=0;") {
		t.Errorf("%d commands: %.40q %.40q", len(cmds), cmds[0], cmds[len(cmds)-1])
	}
}
