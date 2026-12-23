package embedrun

import "math"

// The graphs want math.Exp and math.Erf rounded to float32, a few million
// of each for a long text. A shorter sum gives the float64 to some 45 bits,
// which settles the float32's 24 for all but a few arguments in a million;
// those go to the math package, so every result is the one it gives.

const (
	expErr = 1.0 / (1 << 46) // above the relative error of exp32's sum plus math.Exp's
	erfErr = 1.0 / (1 << 44) // the same for erf32
)

// expTab is 2^(i/64).
var expTab = func() (t [64]float64) {
	for i := range t {
		t[i] = math.Exp2(float64(i) / 64)
	}
	return t
}()

// exp32 is float32(math.Exp(float64(v))).
func exp32(v float32) float32 {
	x := float64(v)
	if x < -105 {
		return 0 // under half the least float32
	}
	if !(x <= 80) {
		return float32(math.Exp(x))
	}
	// x = n*ln2/64 + r, |r| <= ln2/128
	const inv, hi, lo = 64 / math.Ln2, 6.93147180369123816490e-01 / 64, 1.90821492927058770002e-10 / 64
	n := math.Floor(x*inv + 0.5)
	r := (x - n*hi) - n*lo
	p := r + r*r*(1.0/2+r*(1.0/6+r*(1.0/24+r*(1.0/120))))
	i := int(n)
	s := expTab[i&63]
	y := (s + s*p) * math.Float64frombits(uint64(1023+i>>6)<<52)
	if a, b := float32(y-y*expErr), float32(y+y*expErr); a == b {
		return a
	}
	return float32(math.Exp(x))
}

// erfTab[i] is erf's Taylor series at i/64: its value, then the
// coefficients of the distance and of its next five powers.
var erfTab = func() *[4*64 + 1][7]float64 {
	t := new([4*64 + 1][7]float64)
	for i := range t {
		c := float64(i) / 64
		g := 2 / math.SqrtPi * math.Exp(-c*c)
		c2 := c * c
		t[i] = [7]float64{
			math.Erf(c),
			g,
			-g * c,
			g * (4*c2 - 2) / 6,
			-g * c * (8*c2 - 12) / 24,
			g * ((16*c2-48)*c2 + 12) / 120,
			-g * c * ((32*c2-160)*c2 + 120) / 720,
		}
	}
	return t
}()

// erf32 is float32(math.Erf(float64(v))).
func erf32(v float32) float32 {
	x := float64(v)
	w := math.Abs(x)
	if w >= 4 {
		return float32(math.Copysign(1, x)) // within half a float32 step of it
	}
	i := uint(w*64 + 0.5)
	if i >= uint(len(erfTab)) {
		return float32(math.Erf(x)) // not a number
	}
	t := &erfTab[i]
	d := w - float64(i)/64
	y := t[0] + d*(t[1]+d*(t[2]+d*(t[3]+d*(t[4]+d*(t[5]+d*t[6])))))
	if a, b := float32(y-y*erfErr), float32(y+y*erfErr); a == b {
		return float32(math.Copysign(float64(a), x))
	}
	return float32(math.Erf(x))
}
