package app

// Legacy .xls (BIFF8 in an OLE2 compound file), which ExcelPreview reads
// through XLSX.read like .xlsx. azParseSheetFile picks the reader by the
// file's magic; azParseXls reads the Workbook stream's sheets into the
// same rows sheet_to_json({header: 1, defval: null}) gives: shared and
// inline strings, numbers, RK/MULRK, booleans, errors and formula results.

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"strconv"
	"unicode/utf16"
)

var azOLEMagic = []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}

// azParseSheetFile reads an .xlsx or an .xls.
func azParseSheetFile(b []byte) (*apXlsx, error) {
	if bytes.HasPrefix(b, azOLEMagic) {
		return azParseXls(b)
	}
	return apParseXlsx(b)
}

var azErrBadXls = errors.New("unsupported file format")

// azCFB is an OLE2 compound file's FAT view.
type azCFB struct {
	b       []byte
	ss      int // sector size
	fat     []uint32
	minifat []uint32
	mini    []byte // the root's mini stream
	cutoff  uint32
}

func (f *azCFB) sector(i uint32) []byte {
	off := (int(i) + 1) * f.ss
	if off < 0 || off+f.ss > len(f.b) {
		return nil
	}
	return f.b[off : off+f.ss]
}

// chain reads a FAT chain from start, up to size bytes (size < 0: all).
func (f *azCFB) chain(start uint32, size int) []byte {
	var out []byte
	for i, s := 0, start; s < 0xFFFFFFFA && i <= len(f.fat); i++ {
		sec := f.sector(s)
		if sec == nil {
			break
		}
		out = append(out, sec...)
		if size >= 0 && len(out) >= size {
			return out[:size]
		}
		if int(s) >= len(f.fat) {
			break
		}
		s = f.fat[s]
	}
	return out
}

func (f *azCFB) miniChain(start uint32, size int) []byte {
	var out []byte
	for i, s := 0, start; s < 0xFFFFFFFA && i <= len(f.minifat); i++ {
		off := int(s) * 64
		if off+64 > len(f.mini) {
			break
		}
		out = append(out, f.mini[off:off+64]...)
		if len(out) >= size {
			return out[:size]
		}
		if int(s) >= len(f.minifat) {
			break
		}
		s = f.minifat[s]
	}
	return out
}

func azU32s(b []byte) []uint32 {
	out := make([]uint32, len(b)/4)
	for i := range out {
		out[i] = binary.LittleEndian.Uint32(b[i*4:])
	}
	return out
}

// azCFBStream returns the first named stream found in the compound file.
func azCFBStream(b []byte, names ...string) ([]byte, error) {
	if len(b) < 512 || !bytes.HasPrefix(b, azOLEMagic) {
		return nil, azErrBadXls
	}
	shift := binary.LittleEndian.Uint16(b[0x1E:])
	if shift != 9 && shift != 12 {
		return nil, azErrBadXls
	}
	f := &azCFB{b: b, ss: 1 << shift, cutoff: binary.LittleEndian.Uint32(b[0x38:])}
	// DIFAT: 109 in the header, then a chain of DIFAT sectors.
	difat := azU32s(b[0x4C:0x200])
	next, n := binary.LittleEndian.Uint32(b[0x44:]), binary.LittleEndian.Uint32(b[0x48:])
	for i := uint32(0); i < n && next < 0xFFFFFFFA; i++ {
		sec := f.sector(next)
		if sec == nil {
			break
		}
		ids := azU32s(sec)
		difat = append(difat, ids[:len(ids)-1]...)
		next = ids[len(ids)-1]
	}
	for _, id := range difat {
		if id >= 0xFFFFFFFA {
			continue
		}
		if sec := f.sector(id); sec != nil {
			f.fat = append(f.fat, azU32s(sec)...)
		}
	}
	dir := f.chain(binary.LittleEndian.Uint32(b[0x30:]), -1)
	type entry struct {
		name  string
		typ   byte
		start uint32
		size  uint32
	}
	var ents []entry
	for off := 0; off+128 <= len(dir); off += 128 {
		e := dir[off : off+128]
		nl := int(binary.LittleEndian.Uint16(e[0x40:]))
		if nl > 64 {
			nl = 64
		}
		u := make([]uint16, 0, nl/2)
		for i := 0; i+1 < nl; i += 2 {
			if c := binary.LittleEndian.Uint16(e[i:]); c != 0 {
				u = append(u, c)
			}
		}
		ents = append(ents, entry{string(utf16.Decode(u)), e[0x42], binary.LittleEndian.Uint32(e[0x74:]), binary.LittleEndian.Uint32(e[0x78:])})
	}
	if len(ents) == 0 || ents[0].typ != 5 {
		return nil, azErrBadXls
	}
	f.mini = f.chain(ents[0].start, int(ents[0].size))
	f.minifat = azU32s(f.chain(binary.LittleEndian.Uint32(b[0x3C:]), -1))
	for _, want := range names {
		for _, e := range ents {
			if e.typ != 2 || e.name != want {
				continue
			}
			if e.size < f.cutoff {
				return f.miniChain(e.start, int(e.size)), nil
			}
			return f.chain(e.start, int(e.size)), nil
		}
	}
	return nil, azErrBadXls
}

// azBiffRec is one BIFF record.
type azBiffRec struct {
	typ  uint16
	data []byte
	off  int // offset of its header in the stream
}

func azBiffRecords(s []byte, from int) []azBiffRec {
	var out []azBiffRec
	for off := from; off+4 <= len(s); {
		typ := binary.LittleEndian.Uint16(s[off:])
		n := int(binary.LittleEndian.Uint16(s[off+2:]))
		if off+4+n > len(s) {
			break
		}
		out = append(out, azBiffRec{typ, s[off+4 : off+4+n], off})
		off += 4 + n
	}
	return out
}

// azBiffReader reads strings that may run on into CONTINUE records.
type azBiffReader struct {
	segs [][]byte
	i    int
	pos  int
}

func (r *azBiffReader) avail() int {
	if r.i >= len(r.segs) {
		return 0
	}
	return len(r.segs[r.i]) - r.pos
}

func (r *azBiffReader) next() bool {
	r.i++
	r.pos = 0
	return r.i < len(r.segs)
}

func (r *azBiffReader) bytes(n int) []byte {
	var out []byte
	for n > 0 {
		if r.avail() == 0 && !r.next() {
			return out
		}
		k := min(n, r.avail())
		out = append(out, r.segs[r.i][r.pos:r.pos+k]...)
		r.pos += k
		n -= k
	}
	return out
}

func (r *azBiffReader) u8() byte {
	b := r.bytes(1)
	if len(b) < 1 {
		return 0
	}
	return b[0]
}

func (r *azBiffReader) u16() uint16 {
	b := r.bytes(2)
	if len(b) < 2 {
		return 0
	}
	return binary.LittleEndian.Uint16(b)
}

func (r *azBiffReader) u32() uint32 {
	b := r.bytes(4)
	if len(b) < 4 {
		return 0
	}
	return binary.LittleEndian.Uint32(b)
}

// chars reads cch characters; at a CONTINUE boundary a new option byte
// says whether the rest are 8- or 16-bit.
func (r *azBiffReader) chars(cch int, high bool) string {
	u := make([]uint16, 0, cch)
	for len(u) < cch {
		if r.avail() == 0 {
			if !r.next() {
				break
			}
			high = r.u8()&1 != 0
		}
		if high {
			if r.avail() < 2 {
				r.bytes(r.avail())
				continue
			}
			u = append(u, r.u16())
		} else {
			u = append(u, uint16(r.u8()))
		}
	}
	return string(utf16.Decode(u))
}

// richString reads an XLUnicodeRichExtendedString.
func (r *azBiffReader) richString() string {
	cch := int(r.u16())
	fl := r.u8()
	runs, ext := 0, 0
	if fl&8 != 0 {
		runs = int(r.u16())
	}
	if fl&4 != 0 {
		ext = int(r.u32())
	}
	s := r.chars(cch, fl&1 != 0)
	r.bytes(4*runs + ext)
	return s
}

// azBiffString reads an XLUnicodeString (16-bit count) or a
// ShortXLUnicodeString (8-bit) from one record's data.
func azBiffString(d []byte, short bool) string {
	r := &azBiffReader{segs: [][]byte{d}}
	cch := 0
	if short {
		cch = int(r.u8())
	} else {
		cch = int(r.u16())
	}
	fl := r.u8()
	return r.chars(cch, fl&1 != 0)
}

func azRK(rk uint32) float64 {
	var f float64
	if rk&2 != 0 {
		f = float64(int32(rk) >> 2)
	} else {
		f = math.Float64frombits(uint64(rk&0xFFFFFFFC) << 32)
	}
	if rk&1 != 0 {
		f /= 100
	}
	return f
}

func azBiffErr(code byte) string {
	switch code {
	case 0x00:
		return "#NULL!"
	case 0x07:
		return "#DIV/0!"
	case 0x0F:
		return "#VALUE!"
	case 0x17:
		return "#REF!"
	case 0x1D:
		return "#NAME?"
	case 0x24:
		return "#NUM!"
	case 0x2A:
		return "#N/A"
	}
	return "#ERR!"
}

func azNum(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// azParseXls reads a BIFF8 workbook.
func azParseXls(b []byte) (*apXlsx, error) {
	s, err := azCFBStream(b, "Workbook", "Book")
	if err != nil {
		return nil, err
	}
	recs := azBiffRecords(s, 0)
	if len(recs) == 0 || recs[0].typ != 0x0809 || len(recs[0].data) < 2 || binary.LittleEndian.Uint16(recs[0].data) != 0x0600 {
		// BIFF5 and older keep 8-bit codepage strings; not read.
		return nil, azErrBadXls
	}
	type sheet struct {
		name string
		pos  int
	}
	var sheets []sheet
	var sst []string
	for i := 0; i < len(recs); i++ {
		rc := recs[i]
		switch rc.typ {
		case 0x002F: // FILEPASS
			return nil, errors.New("password-protected workbook")
		case 0x0085: // BOUNDSHEET
			if len(rc.data) >= 8 && rc.data[5] == 0 { // worksheets only
				sheets = append(sheets, sheet{azBiffString(rc.data[6:], true), int(binary.LittleEndian.Uint32(rc.data))})
			}
		case 0x00FC: // SST (+ CONTINUE)
			segs := [][]byte{rc.data}
			for i+1 < len(recs) && recs[i+1].typ == 0x003C {
				i++
				segs = append(segs, recs[i].data)
			}
			r := &azBiffReader{segs: segs}
			r.u32()
			n := int(r.u32())
			sst = make([]string, 0, min(n, 1<<20))
			for k := 0; k < n && r.avail()+len(segs)-r.i-1 > 0; k++ {
				sst = append(sst, r.richString())
			}
		case 0x000A: // EOF of the globals
			i = len(recs)
		}
	}
	out := &apXlsx{}
	for _, sh := range sheets {
		rows, cols := azXlsSheet(s, sh.pos, sst)
		out.sheets = append(out.sheets, &apSheet{name: sh.name, rows: rows, cols: cols})
	}
	return out, nil
}

// azXlsSheet reads one worksheet substream's cells into rows.
func azXlsSheet(s []byte, pos int, sst []string) ([][]string, int) {
	type cell struct {
		r, c int
		v    string
	}
	var cells []cell
	add := func(r, c int, v string) { cells = append(cells, cell{r, c, v}) }
	if pos < 0 || pos >= len(s) {
		return nil, 0
	}
	recs := azBiffRecords(s, pos)
	for i := 1; i < len(recs); i++ {
		rc := recs[i]
		d := rc.data
		if rc.typ == 0x000A || rc.typ == 0x0809 {
			break
		}
		if len(d) < 6 {
			continue
		}
		r, c := int(binary.LittleEndian.Uint16(d)), int(binary.LittleEndian.Uint16(d[2:]))
		switch rc.typ {
		case 0x00FD: // LABELSST
			if len(d) >= 10 {
				if k := int(binary.LittleEndian.Uint32(d[6:])); k < len(sst) {
					add(r, c, sst[k])
				}
			}
		case 0x0204: // LABEL
			add(r, c, azBiffString(d[6:], false))
		case 0x0203: // NUMBER
			if len(d) >= 14 {
				add(r, c, azNum(math.Float64frombits(binary.LittleEndian.Uint64(d[6:]))))
			}
		case 0x027E: // RK
			if len(d) >= 10 {
				add(r, c, azNum(azRK(binary.LittleEndian.Uint32(d[6:]))))
			}
		case 0x00BD: // MULRK
			for k, off := 0, 4; off+6 <= len(d)-2; k, off = k+1, off+6 {
				add(r, c+k, azNum(azRK(binary.LittleEndian.Uint32(d[off+2:]))))
			}
		case 0x0205: // BOOLERR
			if len(d) >= 8 {
				if d[7] != 0 {
					add(r, c, azBiffErr(d[6]))
				} else if d[6] != 0 {
					add(r, c, "true")
				} else {
					add(r, c, "false")
				}
			}
		case 0x0006: // FORMULA: its cached result
			if len(d) < 14 {
				continue
			}
			v := d[6:14]
			if v[6] != 0xFF || v[7] != 0xFF {
				add(r, c, azNum(math.Float64frombits(binary.LittleEndian.Uint64(v))))
				continue
			}
			switch v[0] {
			case 0: // the string follows in a STRING record
				if i+1 < len(recs) && recs[i+1].typ == 0x0207 {
					add(r, c, azBiffString(recs[i+1].data, false))
				}
			case 1:
				if v[2] != 0 {
					add(r, c, "true")
				} else {
					add(r, c, "false")
				}
			case 2:
				add(r, c, azBiffErr(v[2]))
			}
		}
	}
	if len(cells) == 0 {
		return nil, 0
	}
	minR, minC, maxR, maxC := math.MaxInt, math.MaxInt, -1, -1
	for _, c := range cells {
		minR, minC, maxR, maxC = min(minR, c.r), min(minC, c.c), max(maxR, c.r), max(maxC, c.c)
	}
	// sheet_to_json starts at the used range's top-left, as the xlsx
	// reader's dimension does.
	nr, nc := min(maxR-minR+1, 200000), min(maxC-minC+1, 2000)
	rows := make([][]string, nr)
	flat := make([]string, nr*nc)
	for i := range rows {
		rows[i] = flat[i*nc : (i+1)*nc : (i+1)*nc]
	}
	for _, c := range cells {
		if r, k := c.r-minR, c.c-minC; r < nr && k < nc {
			rows[r][k] = c.v
		}
	}
	return rows, nc
}
