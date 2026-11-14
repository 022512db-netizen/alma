// Package qrpng is a QR Code encoder standing in for Node's `qrcode`
// package's QRCode.toDataURL(text, {width, margin}) (B95: the Feishu/Lark
// connect QR and the WeChat login QR), copied from desktop-native's Remote
// Access pairing encoder: byte mode, level M (node-qrcode's default), the
// smallest version that fits, and node-qrcode's mask choice (its N1–N4
// penalty, ties to the lower mask). node-qrcode can also split a string
// into numeric/alphanumeric segments; this one always uses byte mode,
// which every reader decodes the same, so the PNG's bytes may differ from
// Node's while the code it shows reads the same.
package qrpng

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"math"
)

// DataURL is QRCode.toDataURL(text, {width, margin}): a width×width PNG as
// a data: URL. ok=false when text is too long for version 40 (node-qrcode
// throws then).
func DataURL(text string, width, margin int) (string, bool) {
	q := encode(text)
	if q == nil {
		return "", false
	}
	if width < q.size+margin*2 {
		// node-qrcode's getScale falls back to scale 4 below the symbol's size.
		width = (q.size + margin*2) * 4
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(renderPNG(q, width, margin)), true
}

// Size is the symbol's module count per side (tests).
func Size(text string) int {
	if q := encode(text); q != nil {
		return q.size
	}
	return 0
}

// qrBlocks and qrEcc are level M's error correction
// block count and codewords per block, by version (index 0 unused).
var (
	qrBlocks = [41]int{0, 1, 1, 1, 2, 2, 4, 4, 4, 5, 5, 5, 8, 9, 9, 10, 10, 11, 13, 14, 16, 17, 17, 18, 20, 21, 23, 25, 26, 28, 29, 31, 33, 35, 37, 38, 40, 43, 45, 47, 49}
	qrEcc    = [41]int{0, 10, 16, 26, 18, 24, 16, 18, 22, 22, 26, 30, 22, 22, 24, 24, 28, 28, 26, 26, 26, 26, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28}
)

// symbol is one symbol: size×size modules, dark where true.
type symbol struct {
	size    int
	mod     [][]bool // [y][x]
	isFunc  [][]bool
	version int
}

func rawModules(ver int) int {
	r := (16*ver+128)*ver + 64
	if ver >= 2 {
		n := ver/7 + 2
		r -= (25*n-10)*n - 55
		if ver >= 7 {
			r -= 36
		}
	}
	return r
}

func dataCodewords(ver int) int {
	return rawModules(ver)/8 - qrEcc[ver]*qrBlocks[ver]
}

// encode encodes text, or returns nil when it is too long
// for version 40.
func encode(text string) *symbol {
	data := []byte(text)
	ver := 0
	for v := 1; v <= 40; v++ {
		ccBits := 8
		if v > 9 {
			ccBits = 16
		}
		if 4+ccBits+8*len(data) <= dataCodewords(v)*8 && len(data) < 1<<ccBits {
			ver = v
			break
		}
	}
	if ver == 0 {
		return nil
	}
	// The bit stream: mode 0100, count, bytes, terminator, pad.
	var bits []bool
	put := func(v, n int) {
		for i := n - 1; i >= 0; i-- {
			bits = append(bits, (v>>i)&1 == 1)
		}
	}
	put(4, 4)
	if ver > 9 {
		put(len(data), 16)
	} else {
		put(len(data), 8)
	}
	for _, b := range data {
		put(int(b), 8)
	}
	capBits := dataCodewords(ver) * 8
	put(0, min(4, capBits-len(bits)))
	put(0, (8-len(bits)%8)%8)
	for pad := 0xEC; len(bits) < capBits; pad ^= 0xEC ^ 0x11 {
		put(pad, 8)
	}
	codewords := make([]byte, len(bits)/8)
	for i, b := range bits {
		if b {
			codewords[i>>3] |= 1 << (7 - i&7)
		}
	}

	q := &symbol{version: ver, size: ver*4 + 17}
	q.mod = make([][]bool, q.size)
	q.isFunc = make([][]bool, q.size)
	for i := range q.mod {
		q.mod[i] = make([]bool, q.size)
		q.isFunc[i] = make([]bool, q.size)
	}
	q.drawFunctionPatterns()
	q.drawCodewords(q.addEccAndInterleave(codewords))

	// node-qrcode's getBestMask.
	best, lowest := 0, math.MaxInt
	for m := 0; m < 8; m++ {
		q.drawFormat(m)
		q.applyMask(m)
		if p := q.penalty(); p < lowest {
			best, lowest = m, p
		}
		q.applyMask(m)
	}
	q.applyMask(best)
	q.drawFormat(best)
	return q
}

func (q *symbol) setFunc(x, y int, dark bool) {
	q.mod[y][x] = dark
	q.isFunc[y][x] = true
}

func (q *symbol) alignPositions() []int {
	if q.version == 1 {
		return nil
	}
	n := q.version/7 + 2
	step := (q.version*8 + n*3 + 5) / (n*4 - 4) * 2
	res := make([]int, n)
	res[0] = 6
	for i, pos := n-1, q.size-7; i >= 1; i, pos = i-1, pos-step {
		res[i] = pos
	}
	return res
}

func (q *symbol) drawFunctionPatterns() {
	for i := 0; i < q.size; i++ {
		q.setFunc(6, i, i%2 == 0)
		q.setFunc(i, 6, i%2 == 0)
	}
	finder := func(cx, cy int) {
		for dy := -4; dy <= 4; dy++ {
			for dx := -4; dx <= 4; dx++ {
				d := max(absInt(dx), absInt(dy))
				x, y := cx+dx, cy+dy
				if x >= 0 && x < q.size && y >= 0 && y < q.size {
					q.setFunc(x, y, d != 2 && d != 4)
				}
			}
		}
	}
	finder(3, 3)
	finder(q.size-4, 3)
	finder(3, q.size-4)
	al := q.alignPositions()
	n := len(al)
	for i := 0; i < n; i++ {
		for j := 0; j < n; j++ {
			if (i == 0 && j == 0) || (i == 0 && j == n-1) || (i == n-1 && j == 0) {
				continue
			}
			for dy := -2; dy <= 2; dy++ {
				for dx := -2; dx <= 2; dx++ {
					q.setFunc(al[i]+dx, al[j]+dy, max(absInt(dx), absInt(dy)) != 1)
				}
			}
		}
	}
	q.drawFormat(0)
	if q.version >= 7 {
		rem := q.version
		for i := 0; i < 12; i++ {
			rem = (rem << 1) ^ ((rem >> 11) * 0x1F25)
		}
		b := q.version<<12 | rem
		for i := 0; i < 18; i++ {
			bit := (b>>i)&1 == 1
			a, c := q.size-11+i%3, i/3
			q.setFunc(a, c, bit)
			q.setFunc(c, a, bit)
		}
	}
}

// drawFormat draws level M's format bits for mask m (both copies).
func (q *symbol) drawFormat(m int) {
	data := 0<<3 | m // M is 00
	rem := data
	for i := 0; i < 10; i++ {
		rem = (rem << 1) ^ ((rem >> 9) * 0x537)
	}
	b := (data<<10 | rem) ^ 0x5412
	bit := func(i int) bool { return (b>>i)&1 == 1 }
	for i := 0; i <= 5; i++ {
		q.setFunc(8, i, bit(i))
	}
	q.setFunc(8, 7, bit(6))
	q.setFunc(8, 8, bit(7))
	q.setFunc(7, 8, bit(8))
	for i := 9; i < 15; i++ {
		q.setFunc(14-i, 8, bit(i))
	}
	for i := 0; i < 8; i++ {
		q.setFunc(q.size-1-i, 8, bit(i))
	}
	for i := 8; i < 15; i++ {
		q.setFunc(8, q.size-15+i, bit(i))
	}
	q.setFunc(8, q.size-8, true)
}

func gfMul(x, y byte) byte {
	z := 0
	for i := 7; i >= 0; i-- {
		z = (z << 1) ^ ((z >> 7) * 0x11D)
		z ^= int((y>>i)&1) * int(x)
	}
	return byte(z)
}

func (q *symbol) addEccAndInterleave(data []byte) []byte {
	nb, ecLen := qrBlocks[q.version], qrEcc[q.version]
	raw := rawModules(q.version) / 8
	nShort := nb - raw%nb
	shortLen := raw / nb
	// The Reed–Solomon divisor of degree ecLen.
	div := make([]byte, ecLen)
	div[ecLen-1] = 1
	root := byte(1)
	for i := 0; i < ecLen; i++ {
		for j := range div {
			div[j] = gfMul(div[j], root)
			if j+1 < len(div) {
				div[j] ^= div[j+1]
			}
		}
		root = gfMul(root, 2)
	}
	var blocks [][]byte
	k := 0
	for i := 0; i < nb; i++ {
		n := shortLen - ecLen
		if i >= nShort {
			n++
		}
		dat := append([]byte(nil), data[k:k+n]...)
		k += n
		ecc := make([]byte, ecLen)
		for _, b := range dat {
			f := b ^ ecc[0]
			copy(ecc, ecc[1:])
			ecc[ecLen-1] = 0
			for j := range ecc {
				ecc[j] ^= gfMul(div[j], f)
			}
		}
		if i < nShort {
			dat = append(dat, 0)
		}
		blocks = append(blocks, append(dat, ecc...))
	}
	var out []byte
	for i := range blocks[0] {
		for j, b := range blocks {
			if i != shortLen-ecLen || j >= nShort {
				out = append(out, b[i])
			}
		}
	}
	return out
}

func (q *symbol) drawCodewords(data []byte) {
	i := 0
	for right := q.size - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5
		}
		for vert := 0; vert < q.size; vert++ {
			for j := 0; j < 2; j++ {
				x := right - j
				y := vert
				if (right+1)&2 == 0 {
					y = q.size - 1 - vert
				}
				if !q.isFunc[y][x] && i < len(data)*8 {
					q.mod[y][x] = (data[i>>3]>>(7-i&7))&1 == 1
					i++
				}
			}
		}
	}
}

func (q *symbol) applyMask(m int) {
	for y := 0; y < q.size; y++ {
		for x := 0; x < q.size; x++ {
			// node-qrcode's getMaskAt(pattern, row i, col j).
			i, j := y, x
			var inv bool
			switch m {
			case 0:
				inv = (i+j)%2 == 0
			case 1:
				inv = i%2 == 0
			case 2:
				inv = j%3 == 0
			case 3:
				inv = (i+j)%3 == 0
			case 4:
				inv = (i/2+j/3)%2 == 0
			case 5:
				inv = (i*j)%2+(i*j)%3 == 0
			case 6:
				inv = ((i*j)%2+(i*j)%3)%2 == 0
			default:
				inv = ((i*j)%3+(i+j)%2)%2 == 0
			}
			if inv && !q.isFunc[y][x] {
				q.mod[y][x] = !q.mod[y][x]
			}
		}
	}
}

// penalty is node-qrcode's N1 + N2 + N3 + N4.
func (q *symbol) penalty() int {
	n := q.size
	get := func(r, c int) int {
		if q.mod[r][c] {
			return 1
		}
		return 0
	}
	pts := 0
	for r := 0; r < n; r++ {
		cntA, cntB := 0, 0
		lastA, lastB := -1, -1
		bitsA, bitsB := 0, 0
		for c := 0; c < n; c++ {
			m := get(r, c)
			if m == lastA {
				cntA++
			} else {
				if cntA >= 5 {
					pts += 3 + cntA - 5
				}
				lastA, cntA = m, 1
			}
			m2 := get(c, r)
			if m2 == lastB {
				cntB++
			} else {
				if cntB >= 5 {
					pts += 3 + cntB - 5
				}
				lastB, cntB = m2, 1
			}
			bitsA = ((bitsA << 1) & 0x7FF) | m
			if c >= 10 && (bitsA == 0x5D0 || bitsA == 0x05D) {
				pts += 40
			}
			bitsB = ((bitsB << 1) & 0x7FF) | m2
			if c >= 10 && (bitsB == 0x5D0 || bitsB == 0x05D) {
				pts += 40
			}
		}
		if cntA >= 5 {
			pts += 3 + cntA - 5
		}
		if cntB >= 5 {
			pts += 3 + cntB - 5
		}
	}
	dark := 0
	for r := 0; r < n; r++ {
		for c := 0; c < n; c++ {
			dark += get(r, c)
			if r < n-1 && c < n-1 {
				s := get(r, c) + get(r, c+1) + get(r+1, c) + get(r+1, c+1)
				if s == 0 || s == 4 {
					pts += 3
				}
			}
		}
	}
	k := int(math.Abs(math.Ceil(float64(dark)*100/float64(n*n)/5) - 10))
	return pts + k*10
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// renderPNG renders the symbol as node-qrcode's toDataURL does:
// a width×width PNG, margin modules of white around it, each pixel the
// module under it at scale width/(size+2·margin).
func renderPNG(q *symbol, width, margin int) []byte {
	img := image.NewGray(image.Rect(0, 0, width, width))
	scale := float64(width) / float64(q.size+margin*2)
	off := float64(margin) * scale
	for i := 0; i < width; i++ {
		for j := 0; j < width; j++ {
			v := uint8(255)
			if float64(i) >= off && float64(j) >= off && float64(i) < float64(width)-off && float64(j) < float64(width)-off {
				r := int(math.Floor((float64(i) - off) / scale))
				c := int(math.Floor((float64(j) - off) / scale))
				if r < q.size && c < q.size && q.mod[r][c] {
					v = 0
				}
			}
			img.SetGray(j, i, color.Gray{Y: v})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}
