package app

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"strconv"
	"strings"
	"testing"
)

func imgVT(cols, rows int) *vtTerm {
	t := newVT(cols, rows)
	t.SetCellSize(10, 20, 1)
	return t
}

// sixelBlock is a Sixel image w wide and h high of one colour.
func sixelBlock(w, h int) string {
	var b strings.Builder
	b.WriteString("\x1bPq\"1;1;")
	b.WriteString(strconv.Itoa(w) + ";" + strconv.Itoa(h) + "#1;2;100;0;0")
	for i := 0; i < (h+5)/6; i++ {
		if i > 0 {
			b.WriteString("-")
		}
		b.WriteString("#1!" + strconv.Itoa(w) + "~")
	}
	b.WriteString("\x1b\\")
	return b.String()
}

func testPNG64(t *testing.T, w, h int, c color.NRGBA) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < w*h; i++ {
		img.Pix[i*4], img.Pix[i*4+1], img.Pix[i*4+2], img.Pix[i*4+3] = c.R, c.G, c.B, c.A
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

// cellImg is the image part a cell shows, or 0.
func cellImg(vt *vtTerm, x, y int) (id uint32, ix, iy int) {
	c := vt.buf.lines[y].Cells[x]
	return c.Img, int(c.IX), int(c.IY)
}

func TestTermSixelImage(t *testing.T) {
	for _, bytewise := range []bool{false, true} {
		vt := imgVT(40, 10)
		s := "ab\r\n   " + sixelBlock(20, 48)
		if bytewise {
			for i := range len(s) {
				vt.Write([]byte{s[i]})
			}
		} else {
			vt.Write([]byte(s))
		}
		// 20×48 in cells of 10×20: 2 columns, 3 rows, from column 3 of row 1.
		id, _, _ := cellImg(vt, 3, 1)
		if id == 0 {
			t.Fatalf("bytewise=%v: no image at 3,1", bytewise)
		}
		im := vt.Image(id)
		if b := im.img.Bounds(); b.Dx() != 20 || b.Dy() != 48 {
			t.Fatalf("image %v", b)
		}
		if c := color.NRGBAModel.Convert(im.img.At(0, 0)).(color.NRGBA); c != (color.NRGBA{255, 0, 0, 255}) {
			t.Errorf("pixel %v", c)
		}
		for _, p := range [][4]int{{3, 1, 0, 0}, {4, 1, 1, 0}, {3, 3, 0, 2}, {4, 3, 1, 2}} {
			if gid, ix, iy := cellImg(vt, p[0], p[1]); gid != id || ix != p[2] || iy != p[3] {
				t.Errorf("cell %d,%d: %d %d,%d", p[0], p[1], gid, ix, iy)
			}
		}
		if gid, _, _ := cellImg(vt, 5, 1); gid != 0 {
			t.Errorf("image wider than it is")
		}
		// The cursor is on its last row, in its first column.
		if x, y, _ := vt.Cursor(); x != 3 || y != 3 {
			t.Errorf("cursor at %d,%d", x, y)
		}
		// Text over it takes its cell.
		vt.Write([]byte("X"))
		if gid, _, _ := cellImg(vt, 3, 3); gid != 0 || vt.buf.lines[3].Cells[3].R != 'X' {
			t.Errorf("text did not take the cell")
		}
	}
}

func TestTermSixelScrolls(t *testing.T) {
	vt := imgVT(20, 4)
	vt.Write([]byte("\r\n\r\n\r\n" + sixelBlock(10, 60))) // 3 rows from the last
	if len(vt.sb) != 2 {
		t.Fatalf("%d lines scrolled", len(vt.sb))
	}
	// Its rows went down as text does: on rows 1 to 3 now.
	for y := 1; y < 4; y++ {
		if id, _, iy := cellImg(vt, 0, y); id == 0 || iy != y-1 {
			t.Errorf("row %d: %d %d", y, id, iy)
		}
	}
	// Further on, they go to the scrollback with the text.
	vt.Write([]byte("\r\n\r\n"))
	if c := vt.sb[len(vt.sb)-1].Cells[0]; c.Img == 0 || c.IY != 0 {
		t.Errorf("its first row in the scrollback: %+v", c)
	}
}

func TestTermDCSNotSixel(t *testing.T) {
	vt := imgVT(20, 4)
	vt.Write([]byte("\x1bP+q544e\x1b\\a\x1bP$qm\x1b\\b\x1bP1000p\x1b\\c"))
	if got := vt.buf.lines[0].text(0, 20); got != "abc" {
		t.Errorf("text %q", got)
	}
	// CAN drops an image coming.
	vt.Write([]byte("\x1bPq#1!5~\x18d"))
	if got := vt.buf.lines[0].text(0, 20); got != "abcd" || vt.imgs != nil {
		t.Errorf("after CAN: %q %v", got, vt.imgs)
	}
}

func TestTermITermImage(t *testing.T) {
	data := testPNG64(t, 60, 40, color.NRGBA{0, 255, 0, 255})
	for _, end := range []string{"\x07", "\x1b\\"} {
		vt := imgVT(40, 10)
		vt.Write([]byte("x\x1b]1337;File=name=YS5wbmc=;inline=1;width=3:" + data + end + "y"))
		// 3 cells of 10 points: 30×20, one row, after the x.
		id, _, _ := cellImg(vt, 1, 0)
		if id == 0 {
			t.Fatal("no image")
		}
		im := vt.Image(id)
		if im.dispW != 30 || im.dispH != 20 {
			t.Errorf("shows at %vx%v", im.dispW, im.dispH)
		}
		if gid, _, _ := cellImg(vt, 3, 0); gid != id {
			t.Errorf("third cell")
		}
		if gid, _, _ := cellImg(vt, 4, 0); gid != 0 {
			t.Errorf("fourth cell")
		}
		// The y goes after it.
		if vt.buf.lines[0].Cells[4].R != 'y' {
			t.Errorf("text after it: %q", vt.buf.lines[0].text(0, 40))
		}
	}
	// A file not inline is a download: nothing shows.
	vt := imgVT(40, 10)
	vt.Write([]byte("\x1b]1337;File=name=eA==:" + data + "\x07z"))
	if vt.imgs != nil || vt.buf.lines[0].text(0, 40) != "z" {
		t.Errorf("download shown")
	}
}

func TestTermITermMultipart(t *testing.T) {
	data := testPNG64(t, 8, 8, color.NRGBA{0, 0, 255, 255})
	vt := imgVT(40, 10)
	s := "\x1b]1337;MultipartFile=inline=1;width=4\x07"
	for i := 0; i < len(data); i += 10 {
		s += "\x1b]1337;FilePart=" + data[i:min(i+10, len(data))] + "\x07"
	}
	vt.Write([]byte(s + "\x1b]1337;FileEnd\x07"))
	id, _, _ := cellImg(vt, 0, 0)
	if id == 0 {
		t.Fatal("no image")
	}
	if im := vt.Image(id); im.dispW != 40 || im.dispH != 40 {
		t.Errorf("shows at %vx%v", im.dispW, im.dispH)
	}
	if x, y, _ := vt.Cursor(); x != 4 || y != 1 {
		t.Errorf("cursor at %d,%d", x, y)
	}
}

func TestTermITermSize(t *testing.T) {
	for _, c := range []struct {
		w, h   string
		keep   bool
		iw, ih int
		ww, wh float32
	}{
		{"", "", true, 100, 50, 100, 50},
		{"auto", "auto", true, 1600, 800, 800, 400}, // fit to 80 cells of 10
		{"10", "", true, 100, 50, 100, 50},
		{"", "5", true, 100, 50, 200, 100},
		{"50px", "", true, 100, 50, 50, 25},
		{"50%", "", true, 100, 50, 400, 200},
		{"10", "10", true, 100, 50, 100, 50},
		{"10", "10", false, 100, 50, 100, 200},
	} {
		w, h := itermSize(&vtITermFile{width: c.w, height: c.h, keepAspect: c.keep}, c.iw, c.ih, 10, 20, 80, 24)
		if w != c.ww || h != c.wh {
			t.Errorf("%+v: %vx%v", c, w, h)
		}
	}
}

func kittyCmds(ctl string, data []byte) string {
	enc := base64.StdEncoding.EncodeToString(data)
	var b strings.Builder
	for i := 0; i < len(enc) || i == 0; i += 100 {
		more := "0"
		if i+100 < len(enc) {
			more = "1"
		}
		b.WriteString("\x1b_G")
		if i == 0 {
			b.WriteString(ctl + ",")
		}
		b.WriteString("m=" + more + ";" + enc[i:min(i+100, len(enc))] + "\x1b\\")
	}
	return b.String()
}

func TestTermKittyImage(t *testing.T) {
	vt := imgVT(40, 10)
	vt.SetCellSize(10, 20, 2) // 20×40 pixels a cell
	pix := bytes.Repeat([]byte{0, 0, 255, 255}, 50*90)
	vt.Write([]byte("ab" + kittyCmds("a=T,f=32,s=50,v=90,i=7", pix) + "c"))
	if got := string(vt.reply); got != "\x1b_Gi=7;OK\x1b\\" {
		t.Errorf("reply %q", got)
	}
	// 50×90 pixels: 3 columns, 3 rows from column 2; the c after it.
	id, _, _ := cellImg(vt, 2, 0)
	if id == 0 {
		t.Fatal("no image")
	}
	if gid, ix, iy := cellImg(vt, 4, 2); gid != id || ix != 2 || iy != 2 {
		t.Errorf("last cell %d %d,%d", gid, ix, iy)
	}
	if vt.buf.lines[2].Cells[5].R != 'c' {
		t.Errorf("text after it: %q", vt.buf.lines[2].text(0, 40))
	}
	// Placed again by its id, without moving the cursor (C=1).
	vt.reply = nil
	vt.Write([]byte("\r\n\x1b_Ga=p,i=7,C=1,q=2\x1b\\"))
	if gid, _, _ := cellImg(vt, 0, 3); gid != id {
		t.Errorf("placement by id")
	}
	if x, y, _ := vt.Cursor(); x != 0 || y != 3 || len(vt.reply) != 0 {
		t.Errorf("cursor at %d,%d, reply %q", x, y, vt.reply)
	}
	// Deleted: every cell of it is clear.
	vt.Write([]byte("\x1b_Ga=d,d=i,i=7\x1b\\"))
	for _, l := range vt.buf.lines {
		for _, c := range l.Cells {
			if c.Img != 0 {
				t.Fatal("deleted image still shows")
			}
		}
	}
}

func TestTermKittyFormats(t *testing.T) {
	vt := imgVT(40, 10)
	// RGB, zlib-compressed.
	var z bytes.Buffer
	zw := zlib.NewWriter(&z)
	zw.Write(bytes.Repeat([]byte{255, 0, 0}, 4*4))
	zw.Close()
	vt.Write([]byte(kittyCmds("a=T,f=24,o=z,s=4,v=4,q=2", z.Bytes())))
	if id, _, _ := cellImg(vt, 0, 0); id == 0 {
		t.Fatal("no rgb image")
	} else if c := color.NRGBAModel.Convert(vt.Image(id).img.At(1, 1)).(color.NRGBA); c != (color.NRGBA{255, 0, 0, 255}) {
		t.Errorf("rgb pixel %v", c)
	}
	// PNG, in c columns and r rows.
	raw, _ := base64.StdEncoding.DecodeString(testPNG64(t, 10, 10, color.NRGBA{0, 255, 0, 255}))
	vt.Write([]byte("\r\n" + kittyCmds("a=T,f=100,c=4,r=2,q=2", raw)))
	if id, _, _ := cellImg(vt, 0, 1); id == 0 {
		t.Fatal("no png image")
	} else if im := vt.Image(id); im.dispW != 40 || im.dispH != 40 {
		t.Errorf("png shows at %vx%v", im.dispW, im.dispH)
	}
}

func TestTermKittyQuery(t *testing.T) {
	vt := imgVT(40, 10)
	// Programs ask before they send: direct is taken, files are not (the
	// file is on the Mac the program runs on, maybe not this one).
	vt.Write([]byte("\x1b_Gi=31,s=1,v=1,a=q,t=d,f=24;AAAA\x1b\\"))
	vt.Write([]byte("\x1b_Gi=32,s=1,v=1,a=q,t=f,f=24;L3RtcC94\x1b\\"))
	got := string(vt.reply)
	if !strings.Contains(got, "\x1b_Gi=31;OK\x1b\\") || !strings.Contains(got, "\x1b_Gi=32;ENOTSUPPORTED") {
		t.Errorf("replies %q", got)
	}
	if vt.imgs != nil && len(vt.imgs) > 0 {
		t.Errorf("a query kept an image")
	}
}

func TestTermImageReports(t *testing.T) {
	vt := imgVT(80, 24)
	vt.SetCellSize(8, 17, 2)
	vt.Write([]byte("\x1b[c\x1b[16t\x1b[14t\x1b[18t"))
	if got := string(vt.reply); got != "\x1b[?1;2;4c\x1b[6;34;16t\x1b[4;816;1280t\x1b[8;24;80t" {
		t.Errorf("replies %q", got)
	}
}

func TestTermImageReflowCuts(t *testing.T) {
	vt := imgVT(10, 4)
	vt.Write([]byte(sixelBlock(60, 18) + "\r\n"))
	vt.Resize(4, 4)
	if id, _, _ := cellImg(vt, 3, 0); id == 0 {
		t.Fatalf("image gone at the cut")
	}
	if id, _, _ := cellImg(vt, 0, 1); id != 0 {
		t.Errorf("image wrapped onto the next row")
	}
}

func TestTermImageSweep(t *testing.T) {
	vt := imgVT(20, 4)
	vt.Write([]byte(sixelBlock(10, 20)))
	if len(vt.imgs) != 1 {
		t.Fatalf("%d images", len(vt.imgs))
	}
	vt.Write([]byte("\x1b[2J"))
	vt.sweepImages(0)
	if len(vt.imgs) != 0 || vt.imgBytes != 0 {
		t.Errorf("an image no cell shows was kept: %d, %d bytes", len(vt.imgs), vt.imgBytes)
	}
}
