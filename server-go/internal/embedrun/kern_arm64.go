package embedrun

import "golang.org/x/sys/cpu"

// Every Mac, and every arm64 CPU since about 2018, has the dot product.
var haveKernels = cpu.ARM64.HasASIMDDP

// vexp16 is y = exp(x-m) for x no greater than m, by math.Exp's own steps
// on this architecture, two at a time.
//
//go:noescape
func vexp16(y, x *float32, m float32, blocks int)

// exps is y = float32(math.Exp(float64(x-m))) for x no greater than m.
func exps(y, x []float32, m float32) {
	if n := len(x) / 16; simd && n > 0 {
		vexp16(&y[0], &x[0], m, n)
		y, x = y[n*16:], x[n*16:]
	}
	for j, v := range x {
		y[j] = exp32(v - m)
	}
}
