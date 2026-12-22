package vt

// sixel decodes the data of a Sixel image (DCS P1;P2;P3 q ... ST), a byte
// at a time, as it arrives, into RGBA pixels. Pixels no sixel set stay
// transparent, so that the cells' background shows through them.
type sixel struct {
	pix        []byte // RGBA, stride w*4
	w, h       int    // the canvas allocated
	maxX, maxY int    // the extent of the pixels set
	rasterW    int    // the size raster attributes declared
	rasterH    int
	x, band    int
	color      int
	repeat     int
	palette    [sixelColors][4]byte
	cmd        byte // '#', '!' or '"' while their parameters come; 0 else
	params     [5]int
	nparams    int
	limit      int // most pixels the image may take
	failed     bool
}

const (
	sixelColors    = 1024
	sixelMaxSide   = 1 << 14
	sixelMaxRepeat = 1 << 14
)

// vt340Colors are the VT340's default colour registers, in percent.
var vt340Colors = [16][3]int{
	{0, 0, 0}, {20, 20, 80}, {80, 13, 13}, {20, 80, 20},
	{80, 20, 80}, {20, 80, 80}, {80, 80, 20}, {53, 53, 53},
	{26, 26, 26}, {33, 33, 60}, {60, 26, 26}, {33, 60, 33},
	{60, 33, 60}, {33, 60, 60}, {60, 60, 33}, {80, 80, 80},
}

func newSixel(limit int) *sixel {
	s := &sixel{limit: limit}
	for i, c := range vt340Colors {
		s.palette[i] = [4]byte{pct(c[0]), pct(c[1]), pct(c[2]), 255}
	}
	for i := 16; i < sixelColors; i++ {
		s.palette[i] = [4]byte{0, 0, 0, 255}
	}
	return s
}

func pct(v int) byte { return byte(min(max(v, 0), 100) * 255 / 100) }

// write decodes data.
func (s *sixel) write(p []byte) {
	for _, b := range p {
		s.put(b)
	}
}

func (s *sixel) put(b byte) {
	if s.cmd != 0 {
		switch {
		case b >= '0' && b <= '9':
			if s.nparams == 0 {
				s.nparams = 1
			}
			if v := &s.params[s.nparams-1]; *v < 1<<20 {
				*v = *v*10 + int(b-'0')
			}
			return
		case b == ';':
			if s.nparams == 0 {
				s.nparams = 1
			}
			if s.nparams < len(s.params) {
				s.params[s.nparams] = 0
				s.nparams++
			}
			return
		}
		s.command()
	}
	switch {
	case b == '#' || b == '!' || b == '"':
		s.cmd = b
		s.params = [5]int{}
		s.nparams = 0
	case b == '$':
		s.x = 0
	case b == '-':
		s.x = 0
		s.band++
	case b >= '?' && b <= '~':
		n := max(s.repeat, 1)
		s.repeat = 0
		s.draw(b-'?', n)
		s.x = min(s.x+n, sixelMaxSide)
	}
}

// command ends the parameters of the command they came for.
func (s *sixel) command() {
	p, n := s.params, s.nparams
	switch s.cmd {
	case '!':
		s.repeat = min(p[0], sixelMaxRepeat)
	case '"':
		// Pan;Pad;Ph;Pv: the aspect ratio, which a screen of square
		// pixels leaves alone, and the size.
		if n >= 4 && p[2] > 0 && p[3] > 0 {
			s.rasterW, s.rasterH = min(p[2], sixelMaxSide), min(p[3], sixelMaxSide)
			s.grow(s.rasterW, s.rasterH)
		}
	case '#':
		c := min(p[0], sixelColors-1)
		if n >= 5 {
			switch p[1] {
			case 1:
				s.palette[c] = hls(p[2], p[3], p[4])
			case 2:
				s.palette[c] = [4]byte{pct(p[2]), pct(p[3]), pct(p[4]), 255}
			}
		}
		s.color = c
	}
	s.cmd = 0
}

// hls is a colour of DEC's HLS, in which blue is at 0°, red at 120° and
// green at 240°.
func hls(h, l, sat int) [4]byte {
	hue := float64((h+240)%360) / 360
	lf, sf := float64(min(l, 100))/100, float64(min(sat, 100))/100
	if sf == 0 {
		v := byte(lf * 255)
		return [4]byte{v, v, v, 255}
	}
	q := lf * (1 + sf)
	if lf >= 0.5 {
		q = lf + sf - lf*sf
	}
	p := 2*lf - q
	f := func(t float64) byte {
		switch {
		case t < 0:
			t++
		case t > 1:
			t--
		}
		var v float64
		switch {
		case t < 1.0/6:
			v = p + (q-p)*6*t
		case t < 0.5:
			v = q
		case t < 2.0/3:
			v = p + (q-p)*(2.0/3-t)*6
		default:
			v = p
		}
		return byte(min(max(v, 0), 1)*255 + 0.5)
	}
	return [4]byte{f(hue + 1.0/3), f(hue), f(hue - 1.0/3), 255}
}

// draw sets the pixels of a sixel's bits, n times across.
func (s *sixel) draw(bits byte, n int) {
	if bits == 0 || s.failed {
		return
	}
	y0 := s.band * 6
	right := min(s.x+n, sixelMaxSide)
	if right <= s.x || y0+6 > sixelMaxSide {
		return
	}
	if !s.grow(right, y0+6) {
		return
	}
	c := s.palette[s.color]
	for i := range 6 {
		if bits&(1<<i) == 0 {
			continue
		}
		y := y0 + i
		row := s.pix[y*s.w*4:]
		for x := s.x; x < right; x++ {
			copy(row[x*4:x*4+4], c[:])
		}
		s.maxY = max(s.maxY, y+1)
	}
	s.maxX = max(s.maxX, right)
}

// grow makes the canvas at least w×h, reporting whether it is.
func (s *sixel) grow(w, h int) bool {
	if w <= s.w && h <= s.h {
		return true
	}
	nw, nh := max(s.w, w), max(s.h, h)
	// Room to grow into, so that an image drawn band by band does not copy
	// its pixels at every band.
	if nh > s.h && s.rasterH == 0 {
		nh = min(max(nh, s.h*2), sixelMaxSide)
	}
	if nw > s.w && s.rasterW == 0 {
		nw = min(max(nw, s.w*2), sixelMaxSide)
	}
	if nw*nh > s.limit {
		s.failed = true
		return false
	}
	pix := make([]byte, nw*nh*4)
	for y := range s.h {
		copy(pix[y*nw*4:], s.pix[y*s.w*4:(y+1)*s.w*4])
	}
	s.pix, s.w, s.h = pix, nw, nh
	return true
}

// image returns the pixels of the image and its size, nothing when it set
// none or did not fit.
func (s *sixel) image() (pix []byte, w, h int) {
	if s.cmd != 0 {
		s.command()
	}
	if s.failed {
		return nil, 0, 0
	}
	w, h = max(s.maxX, s.rasterW), max(s.maxY, s.rasterH)
	if w == 0 || h == 0 || s.maxX == 0 {
		return nil, 0, 0
	}
	if !s.grow(w, h) {
		return nil, 0, 0
	}
	if w == s.w {
		return s.pix[:w*h*4], w, h
	}
	pix = make([]byte, w*h*4)
	for y := range h {
		copy(pix[y*w*4:(y+1)*w*4], s.pix[y*s.w*4:])
	}
	return pix, w, h
}
