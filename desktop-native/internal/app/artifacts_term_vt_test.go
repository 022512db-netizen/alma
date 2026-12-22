package app

import (
	"strings"
	"testing"
)

func vtRow(t *vtTerm, y int) string { return t.ViewLine(y).text(0, t.cols) }

func vtScreen(t *vtTerm) string {
	var rows []string
	for y := 0; y < t.rows; y++ {
		rows = append(rows, strings.TrimRight(vtRow(t, y), " "))
	}
	return strings.TrimRight(strings.Join(rows, "\n"), "\n")
}

func TestVTPrintAndWrap(t *testing.T) {
	vt := newVT(5, 3)
	vt.Write([]byte("hello world"))
	if got := vtScreen(vt); got != "hello\n worl\nd" {
		t.Fatalf("screen %q", got)
	}
	if !vt.ViewLine(0).Wrapped || !vt.ViewLine(1).Wrapped || vt.ViewLine(2).Wrapped {
		t.Fatal("wrapped flags")
	}
	if x, y, _ := vt.Cursor(); x != 1 || y != 2 {
		t.Fatalf("cursor %d,%d", x, y)
	}
	// Pending wrap: the cursor stays on the last column until more comes.
	vt = newVT(5, 3)
	vt.Write([]byte("abcde"))
	if x, y, _ := vt.Cursor(); x != 4 || y != 0 || !vt.buf.wrap {
		t.Fatalf("pending wrap cursor %d,%d", x, y)
	}
	vt.Write([]byte("\r\n"))
	if x, y, _ := vt.Cursor(); x != 0 || y != 1 {
		t.Fatalf("after CRLF %d,%d", x, y)
	}
}

func TestVTUTF8SplitAndWide(t *testing.T) {
	vt := newVT(10, 2)
	b := []byte("a中文é")
	for i := range b {
		vt.Write(b[i : i+1]) // one byte at a time
	}
	l := vt.ViewLine(0)
	if l.Cells[1].R != '中' || l.Cells[1].W != 2 || l.Cells[2].W != 0 || l.Cells[3].R != '文' {
		t.Fatalf("wide cells %+v", l.Cells[:5])
	}
	if got := vtRow(vt, 0); got != "a中文é" {
		t.Fatalf("row %q", got)
	}
	// Combining mark joins the cell before.
	vt.Write([]byte("é"))
	if c := vt.ViewLine(0).Cells[6]; c.R != 'e' || c.Comb != "́" {
		t.Fatalf("combining %+v", c)
	}
	// A wide character that does not fit wraps whole.
	vt = newVT(3, 2)
	vt.Write([]byte("ab中"))
	if got := vtScreen(vt); got != "ab\n中" {
		t.Fatalf("wide wrap %q", got)
	}
}

func TestVTCursorAndErase(t *testing.T) {
	vt := newVT(10, 4)
	vt.Write([]byte("0123456789\r\nabcdefghij\r\nABCDEFGHIJ"))
	vt.Write([]byte("\x1b[2;3H")) // row 2 col 3
	vt.Write([]byte("\x1b[K"))
	if got := vtRow(vt, 1); got != "ab" {
		t.Fatalf("EL0 %q", got)
	}
	vt.Write([]byte("\x1b[1;5H\x1b[1K"))
	if got := vtRow(vt, 0); got != "     56789" {
		t.Fatalf("EL1 %q", got)
	}
	vt.Write([]byte("\x1b[3;4H\x1b[2P"))
	if got := vtRow(vt, 2); got != "ABCFGHIJ" {
		t.Fatalf("DCH %q", got)
	}
	vt.Write([]byte("\x1b[2@"))
	if got := vtRow(vt, 2); got != "ABC  FGHIJ" {
		t.Fatalf("ICH %q", got)
	}
	vt.Write([]byte("\x1b[3X"))
	if got := vtRow(vt, 2); got != "ABC   GHIJ" {
		t.Fatalf("ECH %q", got)
	}
	vt.Write([]byte("\x1b[A\x1b[2C\x1b[BX\x1b[10D>"))
	if got := vtRow(vt, 2); got != ">BC  XGHIJ" {
		t.Fatalf("CUU/CUF/CUD/CUB %q", got)
	}
	vt.Write([]byte("\x1b[2J"))
	if got := vtScreen(vt); got != "" {
		t.Fatalf("ED2 %q", got)
	}
	vt.Write([]byte("\x1b[H\x1b[5Gx\x1b[2;1Hy\x1b[1;1H\x1b[J"))
	if got := vtScreen(vt); got != "" {
		t.Fatalf("ED0 %q", got)
	}
}

func TestVTSGR(t *testing.T) {
	vt := newVT(40, 2)
	vt.Write([]byte("\x1b[31mr\x1b[0m \x1b[1;32mg\x1b[0m \x1b[44mb\x1b[0m"))
	l := vt.ViewLine(0)
	if c := l.Cells[0]; c.Fg != vtIndex(1) || c.At != 0 {
		t.Fatalf("red %+v", c)
	}
	if c := l.Cells[2]; c.Fg != vtIndex(2) || c.At&vtBold == 0 {
		t.Fatalf("bold green %+v", c)
	}
	if c := l.Cells[4]; c.Bg != vtIndex(4) || c.Fg != 0 {
		t.Fatalf("blue bg %+v", c)
	}
	if c := l.Cells[3]; c.Fg != 0 || c.Bg != 0 || c.At != 0 {
		t.Fatalf("reset %+v", c)
	}
	vt.Write([]byte("\x1b[38;5;208;48;2;1;2;3;2;3;4;7;9mX"))
	c := l.Cells[5]
	if c.Fg != vtIndex(208) || c.Bg != vtRGB(1, 2, 3) || c.At != vtDim|vtItalic|vtUnderline|vtInverse|vtStrike {
		t.Fatalf("256/true %+v", c)
	}
	vt.Write([]byte("\x1b[22;23;27;29;39;49m\x1b[38:2::10:20:30m\x1b[4:3mY\x1b[4:0;95;105mZ"))
	if c := l.Cells[6]; c.Fg != vtRGB(10, 20, 30) || c.At != vtUnderline || c.Bg != 0 {
		t.Fatalf("colon forms %+v", c)
	}
	if c := l.Cells[7]; c.Fg != vtIndex(13) || c.Bg != vtIndex(13) || c.At != 0 {
		t.Fatalf("bright %+v", c)
	}
	vt.Write([]byte("\x1b[38:5:33mW\x1b[mV"))
	if c := l.Cells[8]; c.Fg != vtIndex(33) {
		t.Fatalf("38:5 %+v", c)
	}
	if c := l.Cells[9]; c.Fg != 0 || c.At != 0 {
		t.Fatalf("CSI m %+v", c)
	}
	// Erase takes the pen's background (BCE).
	vt.Write([]byte("\x1b[41m\x1b[K\x1b[0m"))
	if c := l.Cells[20]; c.Bg != vtIndex(1) {
		t.Fatalf("BCE %+v", c)
	}
}

func TestVTScrollbackAndViewport(t *testing.T) {
	vt := newVT(10, 3)
	for i := 0; i < 6; i++ {
		vt.Write([]byte("line" + string(rune('0'+i)) + "\r\n"))
	}
	// 6 lines and a prompt row: three went to the scrollback... plus one.
	if len(vt.sb) != 4 {
		t.Fatalf("scrollback %d", len(vt.sb))
	}
	if got := vtScreen(vt); got != "line4\nline5" {
		t.Fatalf("screen %q", got)
	}
	vt.ScrollBy(2)
	if got := vtRow(vt, 0); got != "line2" {
		t.Fatalf("scrolled %q", got)
	}
	if _, _, shown := vt.Cursor(); shown {
		t.Fatal("cursor shows while scrolled off")
	}
	// Output keeps a scrolled-back viewport on its lines.
	vt.Write([]byte("more\r\n"))
	if got := vtRow(vt, 0); got != "line2" {
		t.Fatalf("anchored %q", got)
	}
	vt.ScrollBy(-100)
	if vt.scroll != 0 {
		t.Fatal("scroll to bottom")
	}
	vt.ScrollBy(1000)
	if vt.scroll != len(vt.sb) {
		t.Fatal("scroll clamp")
	}
	top := vt.ViewTop()
	if got := vt.AbsLine(top).text(0, 10); got != "line0" {
		t.Fatalf("abs %q", got)
	}
}

func TestVTScrollRegion(t *testing.T) {
	vt := newVT(5, 5)
	vt.Write([]byte("a\r\nb\r\nc\r\nd\r\ne"))
	vt.Write([]byte("\x1b[2;4r\x1b[4;1H\n"))
	if got := vtScreen(vt); got != "a\nc\nd\n\ne" {
		t.Fatalf("region scroll %q", got)
	}
	if len(vt.sb) != 0 {
		t.Fatal("region scroll leaked into the scrollback")
	}
	vt.Write([]byte("\x1b[2;1H\x1bM"))
	if got := vtScreen(vt); got != "a\n\nc\nd\ne" {
		t.Fatalf("reverse index %q", got)
	}
	vt.Write([]byte("\x1b[3;1H\x1b[L"))
	if got := vtScreen(vt); got != "a\n\n\nc\ne" {
		t.Fatalf("IL %q", got)
	}
	vt.Write([]byte("\x1b[M"))
	if got := vtScreen(vt); got != "a\n\nc\n\ne" {
		t.Fatalf("DL %q", got)
	}
}

func TestVTAltScreen(t *testing.T) {
	vt := newVT(10, 3)
	vt.Write([]byte("shell$ "))
	vt.Write([]byte("\x1b[?1049h\x1b[H\x1b[2Jvim"))
	if !vt.Alt() || vtScreen(vt) != "vim" {
		t.Fatalf("alt %q", vtScreen(vt))
	}
	vt.ScrollBy(5)
	if vt.scroll != 0 {
		t.Fatal("the alt screen has no scrollback")
	}
	vt.Write([]byte("\x1b[?1049l"))
	if vt.Alt() || vtScreen(vt) != "shell$" {
		t.Fatalf("main again %q", vtScreen(vt))
	}
	if x, y, _ := vt.Cursor(); x != 7 || y != 0 {
		t.Fatalf("restored cursor %d,%d", x, y)
	}
}

func TestVTModesAndReplies(t *testing.T) {
	vt := newVT(10, 3)
	vt.Write([]byte("\x1b[?1h\x1b[?2004h\x1b[?25l\x1b[5 q"))
	if !vt.appCursor || !vt.bracketed || vt.cursorShown || vt.cursorStyle != 5 {
		t.Fatal("modes")
	}
	vt.Write([]byte("\x1b[?1l\x1b[?2004l\x1b[?25h"))
	if vt.appCursor || vt.bracketed || !vt.cursorShown {
		t.Fatal("modes off")
	}
	vt.Write([]byte("ab\x1b[6n\x1b[c"))
	if got := string(vt.reply); got != "\x1b[1;3R\x1b[?1;2;4c" {
		t.Fatalf("reply %q", got)
	}
	// OSC titles end at BEL or ST and print nothing.
	vt.Write([]byte("\x1b]0;my title\x07\x1b]2;two\x1b\\c"))
	if vt.title != "two" || vtRow(vt, 0) != "abc" {
		t.Fatalf("osc %q %q", vt.title, vtRow(vt, 0))
	}
	// Autowrap off overwrites the last column.
	vt.Write([]byte("\x1b[?7l\x1b[H0123456789XY"))
	if got := vtRow(vt, 0); got != "012345678Y" {
		t.Fatalf("nowrap %q", got)
	}
	// Tabs.
	vt.Write([]byte("\x1b[?7h\x1b[2;1Ha\tb"))
	if got := vtRow(vt, 1); got != "a       b" {
		t.Fatalf("tab %q", got)
	}
	// DEC special graphics.
	vt.Write([]byte("\x1b[3;1H\x1b(0lqk\x1b(Bx"))
	if got := vtRow(vt, 2); got != "┌─┐x" {
		t.Fatalf("graphics %q", got)
	}
	// Backspace and save/restore.
	vt.Write([]byte("\x1b[3;1H\x1b7\x1b[1;1H\x1b8Z"))
	if got := vtRow(vt, 2); got != "Z─┐x" {
		t.Fatalf("DECSC %q", got)
	}
}

func TestVTResizeReflow(t *testing.T) {
	vt := newVT(10, 3)
	vt.Write([]byte("abcdefghijklmno\r\n$ "))
	if got := vtScreen(vt); got != "abcdefghij\nklmno\n$" {
		t.Fatalf("before %q", got)
	}
	vt.Resize(20, 3)
	if got := vtScreen(vt); got != "abcdefghijklmno\n$" {
		t.Fatalf("wider %q", got)
	}
	if x, y, _ := vt.Cursor(); x != 2 || y != 1 {
		t.Fatalf("cursor after widen %d,%d", x, y)
	}
	vt.Resize(5, 3)
	if got := vtScreen(vt); got != "fghij\nklmno\n$" {
		t.Fatalf("narrower %q", got)
	}
	if len(vt.sb) != 1 || vt.sb[0].text(0, 5) != "abcde" {
		t.Fatalf("scrollback after narrow %d", len(vt.sb))
	}
	if x, y, _ := vt.Cursor(); x != 2 || y != 2 {
		t.Fatalf("cursor after narrow %d,%d", x, y)
	}
	vt.Resize(5, 5)
	if got := vtScreen(vt); got != "abcde\nfghij\nklmno\n$" {
		t.Fatalf("taller %q", got)
	}
	// The alt screen truncates rather than reflowing.
	vt.Write([]byte("\x1b[?1049h\x1b[Hxyzzy"))
	vt.Resize(3, 5)
	if got := vtRow(vt, 0); got != "xyz" {
		t.Fatalf("alt resize %q", got)
	}
}

func TestVTTextAndSelectionCopy(t *testing.T) {
	vt := newVT(5, 3)
	vt.Write([]byte("hello world\r\nnext"))
	top := vt.ViewTop()
	if got := vt.Text(0, 0, top+2, 5); got != "hello world\nnext" {
		t.Fatalf("text %q", got)
	}
	if got := vt.Text(0, 2, 0, 4); got != "ll" {
		t.Fatalf("partial %q", got)
	}
}

func TestVTRuneWidth(t *testing.T) {
	for r, w := range map[rune]int{'a': 1, '中': 2, '한': 2, '😀': 2, '́': 0, '‍': 0, 'é': 1, '─': 1, 'ｱ': 1, 'Ａ': 2} {
		if got := vtRuneWidth(r); got != w {
			t.Errorf("width %U = %d, want %d", r, got, w)
		}
	}
}

// A program asking the terminal's colors (kiro-cli asks OSC 11 to pick its
// light or dark palette) gets the theme's, ended as it asked (X: @_lsmurfs_).
func TestVTColorQueries(t *testing.T) {
	vt := newVT(20, 4)
	vt.Write([]byte("\x1b]11;?\x07"))
	if len(vt.reply) != 0 {
		t.Fatalf("answered with no colors: %q", vt.reply)
	}
	light := artTermThemeFor(false)
	vt.colorOf = light.colorOf
	vt.Write([]byte("\x1b]11;?\x07\x1b]10;?\x1b\\\x1b]10;?;?\x07\x1b]4;1;?;300;?\x07\x1b]11;rgb:0000/0000/0000\x07"))
	want := "\x1b]11;rgb:ffff/ffff/ffff\x07" +
		"\x1b]10;rgb:1a1a/1a1a/1a1a\x1b\\" +
		"\x1b]10;rgb:1a1a/1a1a/1a1a\x07\x1b]11;rgb:ffff/ffff/ffff\x07" +
		"\x1b]4;1;rgb:e4e4/5656/4949\x07"
	if got := string(vt.reply); got != want {
		t.Fatalf("reply %q, want %q", got, want)
	}
	vt.reply = vt.reply[:0]
	vt.colorOf = artTermThemeFor(true).colorOf
	vt.Write([]byte("\x1bc\x1b]11;?\x1b\\"))
	if got := string(vt.reply); got != "\x1b]11;rgb:2828/2c2c/3434\x1b\\" {
		t.Fatalf("after a reset: %q", got)
	}
}
