package terminal

import (
	"math"
	"runtime"
	"strconv"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

var nan = math.NaN()

// maxArrayLike bounds Buffer.from(arrayLike) (Node throws past its own,
// much larger, limit; nothing a terminal sends comes near either).
const maxArrayLike = 1 << 24

// writeData is what pty.write(payload.data) sends for a socket's input
// message; ok is false where node-pty throws. On Unix that is
// Buffer.from: a string as UTF-8, an array (or array-like object, or
// {type:'Buffer', data:[…]}) as bytes; on Windows only a string.
func writeData(v any, present bool) ([]byte, bool) {
	if s, ok := v.(string); ok {
		return jsUTF8(s), true
	}
	if !present || runtime.GOOS == "windows" {
		return nil, false
	}
	switch x := v.(type) {
	case []any:
		return arrayBytes(len(x), func(i int) any { return x[i] }), true
	case *jsonx.Object:
		if l, ok := x.Get("length"); ok && l != nil {
			n, isNum := l.(float64)
			if !isNum {
				return []byte{}, true // fromObject: a non-number length is empty
			}
			if !(n > 0) {
				return []byte{}, true
			}
			if n > maxArrayLike {
				return nil, false
			}
			return arrayBytes(int(n), func(i int) any {
				e, ok := x.Get(strconv.Itoa(i))
				if !ok {
					return nan
				}
				return e
			}), true
		}
		if x.Val("type") == "Buffer" {
			if d, ok := x.Val("data").([]any); ok {
				return arrayBytes(len(d), func(i int) any { return d[i] }), true
			}
		}
	}
	return nil, false
}

// arrayBytes is fromArrayLike: each element through ToUint8.
func arrayBytes(n int, at func(int) any) []byte {
	b := make([]byte, n)
	for i := range b {
		f := jsonx.ToNumber(at(i)) // undefined (a hole) is NaN, null 0
		if math.IsNaN(f) || math.IsInf(f, 0) {
			b[i] = 0
			continue
		}
		f = math.Mod(math.Trunc(f), 256)
		if f < 0 {
			f += 256
		}
		b[i] = byte(f)
	}
	return b
}
