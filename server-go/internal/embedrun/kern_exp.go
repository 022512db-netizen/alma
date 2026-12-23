//go:build !arm64

package embedrun

// exps is y = float32(math.Exp(float64(x-m))) for x no greater than m.
func exps(y, x []float32, m float32) {
	for j, v := range x {
		y[j] = exp32(v - m)
	}
}
