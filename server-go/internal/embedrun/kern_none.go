//go:build !arm64 && !amd64

package embedrun

const haveKernels = false

func qpack16(dst, src *byte, stride, blocks int, flip uint64, sum *int32) { panic("no kernel") }
func qkern4x16(p *qargs)                                                  { panic("no kernel") }
func fkern4x16(p *fargs)                                                  { panic("no kernel") }
func vadd16(z, x, y *float32, xinc, yinc, blocks int)                     { panic("no kernel") }
func vsub16(z, x, y *float32, xinc, yinc, blocks int)                     { panic("no kernel") }
func vmul16(z, x, y *float32, xinc, yinc, blocks int)                     { panic("no kernel") }
func vdiv16(z, x, y *float32, xinc, yinc, blocks int)                     { panic("no kernel") }
func vrange16(x *float32, blocks int) (lo, hi float32)                    { panic("no kernel") }
func vquant16(q *byte, x *float32, scale float32, zp int32, blocks int)   { panic("no kernel") }
func vfloat16(z *float32, x *int32, blocks int)                           { panic("no kernel") }
func vmax16(x *float32, blocks int) float32                               { panic("no kernel") }
func vquot16(y *float32, s float64, blocks int)                           { panic("no kernel") }
