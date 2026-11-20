package jieba

import "math"

// ln is f64::ln as jieba-wasm computes it: wasm32 has no log instruction,
// so rustc calls compiler-builtins' libm log, musl's log.c (FreeBSD
// e_log.c, simplified). Go's math.Log and V8's Math.log differ from it in
// the last bit for some inputs (14, 176, 185, 220, 680 among the dict's
// frequencies), which can flip a tie between routes. Every product is
// wrapped in float64() so the compiler cannot fuse it into an FMA.
func ln(x float64) float64 {
	const (
		ln2Hi = 6.93147180369123816490e-01
		ln2Lo = 1.90821492927058770002e-10
		lg1   = 6.666666666666735130e-01
		lg2   = 3.999999999940941908e-01
		lg3   = 2.857142874366239149e-01
		lg4   = 2.222219843214978396e-01
		lg5   = 1.818357216161805012e-01
		lg6   = 1.531383769920937332e-01
		lg7   = 1.479819860511658591e-01
	)
	ui := math.Float64bits(x)
	hx := uint32(ui >> 32)
	k := int32(0)
	if hx < 0x00100000 || hx>>31 != 0 {
		if ui<<1 == 0 {
			return math.Inf(-1)
		}
		if hx>>31 != 0 {
			return math.NaN()
		}
		// subnormal: scale up
		k -= 54
		x = float64(x * 0x1p54)
		ui = math.Float64bits(x)
		hx = uint32(ui >> 32)
	} else if hx >= 0x7ff00000 {
		return x
	} else if hx == 0x3ff00000 && ui<<32 == 0 {
		return 0
	}
	// reduce x into [sqrt(2)/2, sqrt(2)]
	hx += 0x3ff00000 - 0x3fe6a09e
	k += int32(hx>>20) - 0x3ff
	hx = (hx & 0x000fffff) + 0x3fe6a09e
	ui = uint64(hx)<<32 | ui&0xffffffff
	x = math.Float64frombits(ui)

	f := x - 1.0
	hfsq := float64(float64(0.5*f) * f)
	s := f / (2.0 + f)
	z := float64(s * s)
	w := float64(z * z)
	t1 := float64(w * (lg2 + float64(w*(lg4+float64(w*lg6)))))
	t2 := float64(z * (lg1 + float64(w*(lg3+float64(w*(lg5+float64(w*lg7)))))))
	r := t2 + t1
	dk := float64(k)
	return float64(s*(hfsq+r)) + float64(dk*ln2Lo) - hfsq + f + float64(dk*ln2Hi)
}
