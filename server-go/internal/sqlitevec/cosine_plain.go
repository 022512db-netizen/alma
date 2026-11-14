//go:build !arm64

package sqlitevec

// sums off arm64: each product rounds to float32 before the add (the
// conversions stop Go from fusing them, which it would at GOAMD64=v3), as in
// the npm x64 builds of sqlite-vec.
func sums(a, b []float32) (dot, aMag, bMag float32) {
	for i := range a {
		x, y := a[i], b[i]
		dot += float32(x * y)
		aMag += float32(x * x)
		bMag += float32(y * y)
	}
	return
}
