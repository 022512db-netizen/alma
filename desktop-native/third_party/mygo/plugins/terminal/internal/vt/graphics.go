package vt

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"strconv"
	"strings"

	_ "golang.org/x/image/bmp"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

// graphics takes the images of Sixel (DCS q) and of iTerm2 (OSC 1337
// File=) out of a program's output, which libghostty-vt leaves alone, and
// puts each back as the same picture in the Kitty graphics protocol, which
// it draws: the view, its layers and the mirrors of a terminal then have
// one kind of image. Everything else goes on as it came, byte for byte; the
// start of an escape sequence waits for the bytes that tell whether it is
// one of these.
//
// A Sixel image goes where the cursor is, and the cursor then goes down to
// the image's last row, in the column it started, as in xterm with sixel
// scrolling: the newline a program writes after it goes under it.
// An iTerm2 image takes the size its arguments ask, in cells, pixels or a
// percentage of the screen, fit to the screen's width when it asks none;
// the cursor goes after it on its last row.
type graphics struct {
	st   int
	hold []byte // the start of a sequence that may be one of ours
	six  *sixel
	body []byte // an OSC 1337 file's arguments and data
	kind int    // what the OSC 1337 is
	part *itermFile
}

const (
	gGround = iota
	gEsc
	gDCS
	gSixel
	gSixelEsc
	gOSC
	gFile
	gFileEsc
)

// Kinds of OSC 1337 we take.
const (
	oscFile = iota
	oscMultipart
	oscPart
	oscEnd
)

var oscPrefixes = [...]string{
	oscFile:      "1337;File=",
	oscMultipart: "1337;MultipartFile=",
	oscPart:      "1337;FilePart=",
	oscEnd:       "1337;FileEnd",
}

const (
	// maxFileBytes is the most base64 an iTerm2 image may send.
	maxFileBytes = 64 << 20
	// maxImagePixels is the most pixels an image may take.
	maxImagePixels = 1 << 24
	// kittyChunk is the base64 bytes of one Kitty graphics command.
	kittyChunk = 4096
)

// screen is what images are laid out by: the size of the screen in cells
// and of a cell in pixels.
type screen struct {
	cols, rows, cellW, cellH int
}

// write processes p: out gets what passes and what replaces images.
func (g *graphics) write(p []byte, sc func() screen, out func([]byte)) {
	for i := 0; i < len(p); {
		b := p[i]
		switch g.st {
		case gGround:
			j := bytes.IndexByte(p[i:], 0x1b)
			if j < 0 {
				out(p[i:])
				return
			}
			if j > 0 {
				out(p[i : i+j])
			}
			i += j + 1
			g.hold = append(g.hold[:0], 0x1b)
			g.st = gEsc
			continue
		case gEsc:
			switch b {
			case 'P':
				g.hold = append(g.hold, b)
				g.st = gDCS
			case ']':
				g.hold = append(g.hold, b)
				g.st = gOSC
			default:
				// Not ours: the ESC goes on, and b is read again.
				g.pass(out)
				continue
			}
		case gDCS:
			switch {
			case b >= '0' && b <= '9' || b == ';':
				g.hold = append(g.hold, b)
				if len(g.hold) > 32 {
					g.pass(out)
				}
			case b == 'q':
				g.startSixel()
			default:
				g.pass(out)
				continue
			}
		case gSixel:
			j := i
			for j < len(p) && p[j] != 0x1b && p[j] != 0x18 && p[j] != 0x1a {
				j++
			}
			if g.six != nil {
				g.six.write(p[i:j])
			}
			if j == len(p) {
				return
			}
			i = j + 1
			if p[j] == 0x1b {
				g.st = gSixelEsc
			} else {
				g.six, g.st = nil, gGround // cancelled
			}
			continue
		case gSixelEsc:
			g.endSixel(sc, out)
			if b == '\\' {
				g.st = gGround
				break
			}
			// Another sequence ends the image and starts.
			g.hold = append(g.hold[:0], 0x1b)
			g.st = gEsc
			continue
		case gOSC:
			g.hold = append(g.hold, b)
			got := string(g.hold[2:])
			matched, maybe := -1, false
			for k, pre := range oscPrefixes {
				if got == pre {
					matched = k
				} else if strings.HasPrefix(pre, got) {
					maybe = true
				}
			}
			switch {
			case matched >= 0:
				g.kind, g.st = matched, gFile
				g.body = g.body[:0]
				g.hold = g.hold[:0]
			case !maybe:
				g.hold = g.hold[:len(g.hold)-1]
				g.pass(out)
				continue
			}
		case gFile:
			j := i
			for j < len(p) && p[j] != 0x07 && p[j] != 0x1b && p[j] != 0x18 && p[j] != 0x1a {
				j++
			}
			if len(g.body)+j-i <= maxFileBytes {
				g.body = append(g.body, p[i:j]...)
			} else {
				g.kind = -1 // too big: read to its end and dropped
			}
			if j == len(p) {
				return
			}
			i = j + 1
			switch p[j] {
			case 0x07:
				g.endFile(sc, out)
				g.st = gGround
			case 0x1b:
				g.st = gFileEsc
			default:
				g.st = gGround
			}
			continue
		case gFileEsc:
			g.endFile(sc, out)
			if b == '\\' {
				g.st = gGround
				break
			}
			g.hold = append(g.hold[:0], 0x1b)
			g.st = gEsc
			continue
		}
		i++
	}
}

// pass lets the bytes held go on as they came, for the byte after them to
// be read in the ground state.
func (g *graphics) pass(out func([]byte)) {
	out(g.hold)
	g.hold = g.hold[:0]
	g.st = gGround
}

func (g *graphics) reset() {
	g.st, g.six, g.part = gGround, nil, nil
	g.hold, g.body = g.hold[:0], nil
}

func (g *graphics) startSixel() {
	g.six = newSixel(maxImagePixels)
	g.hold = g.hold[:0]
	g.st = gSixel
}

func (g *graphics) endSixel(sc func() screen, out func([]byte)) {
	s := g.six
	g.six = nil
	if s == nil {
		return
	}
	pix, w, h := s.image()
	if pix == nil {
		return
	}
	scr := sc()
	// The cursor stays at the image's top left, then goes down a row at a
	// time, scrolling as text would, to its last row.
	kitty(out, pix, w, h, "C=1")
	rows := (h + scr.cellH - 1) / max(scr.cellH, 1)
	out(bytes.Repeat([]byte("\x1bD"), rows-1))
}

// itermFile is an OSC 1337 file's arguments.
type itermFile struct {
	inline        bool
	width, height string
	keepAspect    bool
	data          []byte
}

func parseFileArgs(s string) *itermFile {
	f := &itermFile{keepAspect: true}
	for _, kv := range strings.Split(s, ";") {
		k, v, _ := strings.Cut(kv, "=")
		switch k {
		case "inline":
			f.inline = v == "1"
		case "width":
			f.width = v
		case "height":
			f.height = v
		case "preserveAspectRatio":
			f.keepAspect = v != "0"
		}
	}
	return f
}

func (g *graphics) endFile(sc func() screen, out func([]byte)) {
	body := g.body
	g.body = g.body[:0]
	switch g.kind {
	case oscFile:
		args, data, ok := bytes.Cut(body, []byte{':'})
		if !ok {
			return
		}
		f := parseFileArgs(string(args))
		f.data = data
		g.showFile(f, sc, out)
	case oscMultipart:
		g.part = parseFileArgs(string(body))
	case oscPart:
		if g.part != nil {
			if len(g.part.data)+len(body) > maxFileBytes {
				g.part = nil
				return
			}
			g.part.data = append(g.part.data, body...)
		}
	case oscEnd:
		if f := g.part; f != nil {
			g.part = nil
			g.showFile(f, sc, out)
		}
	}
}

// showFile shows an iTerm2 image, when it is one to show inline (one not,
// a download, is dropped).
func (g *graphics) showFile(f *itermFile, sc func() screen, out func([]byte)) {
	if !f.inline {
		return
	}
	raw, err := base64.StdEncoding.DecodeString(strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == ' ' {
			return -1
		}
		return r
	}, string(f.data)))
	if err != nil {
		if raw, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(string(f.data), "=")); err != nil {
			return
		}
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > maxImagePixels {
		return
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return
	}
	scr := sc()
	w, h := fileSize(f, cfg.Width, cfg.Height, scr)
	if w <= 0 || h <= 0 || w*h > maxImagePixels {
		return
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	if b := img.Bounds(); b.Dx() == w && b.Dy() == h {
		draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Src)
	} else {
		xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
	}
	kitty(out, dst.Pix, w, h, "")
}

// fileSize is the size in pixels an iTerm2 image takes: what its width and
// height ask (N cells, Npx, N% of the screen, or auto), the other from its
// aspect ratio when it keeps it, and its own size, fit to the screen's
// width, when it asks none.
func fileSize(f *itermFile, iw, ih int, scr screen) (w, h int) {
	cw, ch := max(scr.cellW, 1), max(scr.cellH, 1)
	dim := func(v string, cell, screen int) int {
		v = strings.TrimSpace(v)
		switch {
		case v == "" || v == "auto":
			return 0
		case strings.HasSuffix(v, "px"):
			n, _ := strconv.Atoi(strings.TrimSuffix(v, "px"))
			return n
		case strings.HasSuffix(v, "%"):
			n, _ := strconv.Atoi(strings.TrimSuffix(v, "%"))
			return screen * n / 100
		}
		n, _ := strconv.Atoi(v)
		return n * cell
	}
	sw, sh := scr.cols*cw, scr.rows*ch
	w, h = dim(f.width, cw, sw), dim(f.height, ch, sh)
	switch {
	case w > 0 && h > 0:
		if f.keepAspect {
			// Fit in the box.
			if w*ih > h*iw {
				w = max(1, iw*h/ih)
			} else {
				h = max(1, ih*w/iw)
			}
		}
	case w > 0:
		h = max(1, ih*w/iw)
	case h > 0:
		w = max(1, iw*h/ih)
	default:
		w, h = iw, ih
		if sw > 0 && w > sw {
			w, h = sw, max(1, ih*sw/iw)
		}
	}
	return min(w, sixelMaxSide), min(h, sixelMaxSide)
}

// kitty writes RGBA pixels as a Kitty graphics image placed at the cursor,
// with no answer to the program.
func kitty(out func([]byte), pix []byte, w, h int, opts string) {
	enc := base64.StdEncoding.EncodeToString(pix)
	first := "a=T,f=32,q=2,s=" + strconv.Itoa(w) + ",v=" + strconv.Itoa(h)
	if opts != "" {
		first += "," + opts
	}
	var b bytes.Buffer
	for i := 0; i < len(enc) || i == 0; i += kittyChunk {
		chunk := enc[i:min(i+kittyChunk, len(enc))]
		more := "0"
		if i+kittyChunk < len(enc) {
			more = "1"
		}
		b.Reset()
		b.WriteString("\x1b_G")
		if i == 0 {
			b.WriteString(first)
			b.WriteString(",")
		}
		b.WriteString("m=" + more + ";")
		b.WriteString(chunk)
		b.WriteString("\x1b\\")
		out(b.Bytes())
	}
}
