// Package macnotify is electron/personal/macNotifications.ts: Mac
// notifications as a source for the personal agent's routing (G38b).
//
// macOS keeps every delivered notification in Notification Center's SQLite
// database (record.data is a binary plist: app, title, subtitle, body). The
// folder is TCC-protected, so reading it needs Full Disk Access; without it
// the watcher reports needs_access and does nothing. The live database is in
// WAL mode and owned by usernoted, so each poll copies db + db-wal into a
// private folder and reads the copy.
package macnotify

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"time"
	"unicode/utf16"
)

// macEpoch is Apple's reference date (2001-01-01) in Unix seconds.
const macEpoch = 978307200

// UID is a plist UID object ({uid: n} in Node).
type UID struct{ UID float64 }

// ParseBinaryPlist is parseBinaryPlist: a small bplist00 reader, enough for
// Notification Center records. Values: map[string]any, []any, string,
// float64 (every number, as Node's Number), bool, nil, time.Time, []byte,
// UID. Anything not a well-formed binary plist is an error.
func ParseBinaryPlist(buf []byte) (v any, err error) {
	if len(buf) < 40 || string(buf[:8]) != "bplist00" {
		return nil, errors.New("not a binary plist")
	}
	t := len(buf) - 32
	offsetSize := int(buf[t+6])
	refSize := int(buf[t+7])
	numObjects := binary.BigEndian.Uint64(buf[t+8:])
	top := binary.BigEndian.Uint64(buf[t+16:])
	tableAt := binary.BigEndian.Uint64(buf[t+24:])
	if offsetSize == 0 || refSize == 0 || numObjects == 0 || top >= numObjects ||
		numObjects > uint64(t) || tableAt+numObjects*uint64(offsetSize) > uint64(t) {
		return nil, errors.New("bad plist trailer")
	}
	// Node's Buffer reads throw past the end; here an index panic is that error.
	defer func() {
		if r := recover(); r != nil {
			v, err = nil, fmt.Errorf("bad plist: %v", r)
		}
	}()
	p := &plist{buf: buf, offsetSize: offsetSize, refSize: refSize, num: int(numObjects), tableAt: int(tableAt)}
	return p.read(int(top))
}

type plist struct {
	buf                 []byte
	offsetSize, refSize int
	num, tableAt, depth int
}

func (p *plist) uint(at, size int) float64 {
	v := 0.0
	for i := 0; i < size; i++ {
		v = v*256 + float64(p.buf[at+i])
	}
	return v
}

func (p *plist) idx(at, size int) int {
	v := p.uint(at, size)
	if v > float64(len(p.buf))*2 {
		panic("index out of range")
	}
	return int(v)
}

func (p *plist) read(ref int) (any, error) {
	if ref < 0 || ref >= p.num {
		return nil, errors.New("bad object ref")
	}
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > 512 {
		return nil, errors.New("plist too deep")
	}
	return p.readAt(p.idx(p.tableAt+ref*p.offsetSize, p.offsetSize))
}

// lengthAt: a length nibble 0xF means an int object follows with the length.
func (p *plist) lengthAt(at int) (n, start int) {
	nib := int(p.buf[at] & 0x0f)
	if nib != 0x0f {
		return nib, at + 1
	}
	size := 1 << (p.buf[at+1] & 0x0f)
	return p.idx(at+2, size), at + 2 + size
}

func (p *plist) readAt(at int) (any, error) {
	marker := p.buf[at]
	kind, info := marker>>4, int(marker&0x0f)
	switch kind {
	case 0x0:
		switch info {
		case 0x08:
			return false, nil
		case 0x09:
			return true, nil
		}
		return nil, nil
	case 0x1:
		size := 1 << info
		switch size {
		case 8:
			return float64(int64(binary.BigEndian.Uint64(p.buf[at+1 : at+9]))), nil
		case 16:
			return float64(int64(binary.BigEndian.Uint64(p.buf[at+9 : at+17]))), nil
		}
		return p.uint(at+1, size), nil
	case 0x2:
		if info == 2 {
			return float64(math.Float32frombits(binary.BigEndian.Uint32(p.buf[at+1 : at+5]))), nil
		}
		return math.Float64frombits(binary.BigEndian.Uint64(p.buf[at+1 : at+9])), nil
	case 0x3:
		return MacTime(math.Float64frombits(binary.BigEndian.Uint64(p.buf[at+1 : at+9]))), nil
	case 0x4:
		n, start := p.lengthAt(at)
		return append([]byte(nil), p.buf[start:start+n]...), nil
	case 0x5:
		n, start := p.lengthAt(at)
		r := make([]rune, n)
		for i, b := range p.buf[start : start+n] {
			r[i] = rune(b) // latin1
		}
		return string(r), nil
	case 0x6:
		n, start := p.lengthAt(at)
		raw := p.buf[start : start+2*n]
		u := make([]uint16, n)
		for i := range u {
			u[i] = binary.BigEndian.Uint16(raw[2*i:])
		}
		return string(utf16.Decode(u)), nil
	case 0x8:
		return UID{p.uint(at+1, info+1)}, nil
	case 0xa, 0xc:
		n, start := p.lengthAt(at)
		out := make([]any, 0, min(n, 1024))
		for i := 0; i < n; i++ {
			v, err := p.read(p.idx(start+i*p.refSize, p.refSize))
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, nil
	case 0xd:
		n, start := p.lengthAt(at)
		out := map[string]any{}
		for i := 0; i < n; i++ {
			k, err := p.read(p.idx(start+i*p.refSize, p.refSize))
			if err != nil {
				return nil, err
			}
			v, err := p.read(p.idx(start+(n+i)*p.refSize, p.refSize))
			if err != nil {
				return nil, err
			}
			out[keyString(k)] = v
		}
		return out, nil
	}
	return nil, fmt.Errorf("unsupported plist object 0x%x", marker)
}

// MacTime is a Mac absolute time (seconds since 2001) as a time.
func MacTime(sec float64) time.Time {
	return time.UnixMilli(int64(math.Trunc((sec + macEpoch) * 1000))).UTC()
}

// keyString is String(k) for the key kinds a record holds.
func keyString(k any) string {
	switch v := k.(type) {
	case string:
		return v
	case nil:
		return "null"
	case bool:
		if v {
			return "true"
		}
		return "false"
	case float64:
		if v == math.Trunc(v) && math.Abs(v) < 1e21 {
			return fmt.Sprintf("%d", int64(v))
		}
		return fmt.Sprint(v)
	}
	return fmt.Sprint(k)
}
