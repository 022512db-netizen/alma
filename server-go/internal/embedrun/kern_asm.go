//go:build arm64 || amd64

package embedrun

// qpack16 readies sixteen columns of B for qkern4x16: blocks*16 rows,
// stride bytes apart, each byte xored with flip's. sum gets each column's
// total as int8.
//
//go:noescape
func qpack16(dst, src *byte, stride, blocks int, flip uint64, sum *int32)

//go:noescape
func qkern4x16(p *qargs)

//go:noescape
func fkern4x16(p *fargs)

// The elementwise kernels do blocks of sixteen; xinc and yinc are the bytes
// an input moves on by each block (64, or 0 to repeat it).
//
//go:noescape
func vadd16(z, x, y *float32, xinc, yinc, blocks int)

//go:noescape
func vsub16(z, x, y *float32, xinc, yinc, blocks int)

//go:noescape
func vmul16(z, x, y *float32, xinc, yinc, blocks int)

//go:noescape
func vdiv16(z, x, y *float32, xinc, yinc, blocks int)

//go:noescape
func vrange16(x *float32, blocks int) (lo, hi float32)

// vquant16 is q = clamp(round(x/scale) + zp, 0, 255), ties to even.
//
//go:noescape
func vquant16(q *byte, x *float32, scale float32, zp int32, blocks int)

//go:noescape
func vfloat16(z *float32, x *int32, blocks int)

// vmax16 is the greatest of x.
//
//go:noescape
func vmax16(x *float32, blocks int) float32

// vquot16 is y = y/s, divided as float64.
//
//go:noescape
func vquot16(y *float32, s float64, blocks int)
