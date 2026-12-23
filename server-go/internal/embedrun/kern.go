package embedrun

import "math"

// The matrix products, the elementwise steps and the quantizing are where a
// text's time goes, so they run on the CPU's vector unit where there is one
// this package knows (kern_arm64.s, kern_amd64.s) and in plain Go elsewhere.
// Both give the same bits: the vectors these models make are compared with
// ones stored earlier, and an int8 graph turns one last-place difference
// into another embedding.

// simd says the vector kernels are in use. Tests turn it off to compare.
var simd = haveKernels

// qargs is one call of qkern4x16: four rows of A times sixteen packed
// columns of B, over n blocks of sixteen k. The layout is the assembly's.
type qargs struct {
	a    [4]*byte  // each n*16 bytes
	out  [4]*int32 // each 16 values, overwritten
	init *int32    // 16 values every row starts from
	b    *byte     // qpack16's output
	n    int
	flip uint64 // xored into every byte of A
}

// fargs is one call of fkern4x16: four rows of A times sixteen columns of
// B, summed over n values of k. The layout is the assembly's.
type fargs struct {
	a      [4]*float32
	out    [4]*float32 // each 16 values, overwritten
	b      *float32
	stride int // bytes from one row of B to the next
	n      int
}

const flip8 = 0x8080808080808080 // uint8 v as int8 v-128

// mulChunk is the least work, in multiply-adds, worth a goroutine: tens of
// microseconds, well over what starting one and waking a thread costs.
const mulChunk = 4 << 20

func chunk(work int) int { return max(1, mulChunk/max(work, 1)) }

// mulInt is out[m][j] = Σk (a[m][k]-azp)·(b[k][j]-bzp[j]) in int32. as and
// bs say a and b hold int8.
func mulInt(a, b []byte, as, bs bool, azp int32, bzp []int32, M, K, N int, out []int32) {
	n0, k0 := 0, 0
	if simd && K >= 16 {
		n0, k0 = N&^15, K&^15
	}
	sumA := make([]int32, M)
	anyZ := false
	for _, z := range bzp {
		anyZ = anyZ || z != 0
	}
	if anyZ {
		for m := range M {
			var s int32
			if as {
				for _, v := range a[m*K : (m+1)*K] {
					s += int32(int8(v))
				}
			} else {
				for _, v := range a[m*K : (m+1)*K] {
					s += int32(v)
				}
			}
			sumA[m] = s - int32(K)*azp
		}
	}
	if n0 > 0 {
		parFor(n0/16, chunk(M*K*16), func(lo, hi int) {
			mulIntStrips(a, b, as, bs, azp, M, K, N, k0, lo, hi, out)
		})
	}
	if n0 < N || k0 < K {
		parFor(M, chunk(K*(N-n0)+(K-k0)*n0), func(lo, hi int) {
			mulIntPlain(a, b, as, bs, azp, lo, hi, K, N, n0, k0, out)
		})
	}
	if anyZ {
		for m, s := range sumA {
			row := out[m*N : (m+1)*N]
			for j := range row {
				row[j] -= s * bzp[j]
			}
		}
	}
}

// mulIntStrips does columns 16*lo to 16*hi over the first k0 values of k.
//
// Bytes are multiplied as int8: with a' = a-128 for uint8 (b alike),
// Σ (a-azp)·b = Σ a'·b' + c·Σ b' + the zero-point term mulInt takes off,
// which is why it uses b as given; here b' differs from b by 128 for
// uint8, and that share is added back.
func mulIntStrips(a, b []byte, as, bs bool, azp int32, M, K, N, k0, lo, hi int, out []int32) {
	pk := make([]byte, k0*16)
	c, fa := -azp, uint64(0)
	if !as {
		c, fa = 128-azp, flip8
	}
	fb := uint64(0)
	if !bs {
		fb = flip8
	}
	// back[m] is 128·Σk (a[m][k]-azp), what b' lacks of b.
	var back []int32
	if !bs {
		back = make([]int32, M)
		for m := range M {
			var s int32
			for _, v := range a[m*K : m*K+k0] {
				if as {
					s += int32(int8(v))
				} else {
					s += int32(v)
				}
			}
			back[m] = 128 * (s - int32(k0)*azp)
		}
	}
	var sum, init, spare [16]int32
	args := qargs{init: &init[0], b: &pk[0], n: k0 / 16, flip: fa}
	for s := lo; s < hi; s++ {
		j0 := s * 16
		qpack16(&pk[0], &b[j0], N, k0/16, fb, &sum[0])
		for j := range init {
			init[j] = c * sum[j]
		}
		for m := 0; m < M; m += 4 {
			for r := range 4 {
				if m+r < M {
					args.a[r], args.out[r] = &a[(m+r)*K], &out[(m+r)*N+j0]
				} else {
					args.a[r], args.out[r] = &a[(M-1)*K], &spare[0]
				}
			}
			qkern4x16(&args)
		}
		if back != nil {
			for m, v := range back {
				o := out[m*N+j0 : m*N+j0+16]
				for j := range o {
					o[j] += v
				}
			}
		}
	}
}

// mulIntPlain does what the strips left: columns from n0 on over every k,
// and the columns before n0 over k from k0 on. Those before n0 already
// hold a sum.
func mulIntPlain(a, b []byte, as, bs bool, azp int32, lo, hi, K, N, n0, k0 int, out []int32) {
	for m := lo; m < hi; m++ {
		acc := out[m*N : (m+1)*N]
		clear(acc[n0:])
		for k, v := range a[m*K : (m+1)*K] {
			x := int32(v) - azp
			if as {
				x = int32(int8(v)) - azp
			}
			if x == 0 {
				continue
			}
			j0 := n0
			if k >= k0 {
				j0 = 0
			}
			row, acc := b[k*N+j0:(k+1)*N], acc[j0:]
			if bs {
				for j, v := range row {
					acc[j] += x * int32(int8(v))
				}
			} else {
				for j, v := range row {
					acc[j] += x * int32(v)
				}
			}
		}
	}
}

// mulFloat is the rows lo to hi of the M×N product of a (M×K) and b (K×N),
// each sum taken over k in order.
func mulFloat(a, b []float32, lo, hi, K, N int, out []float32) {
	if !simd || K == 0 {
		mulFloatPlain(a, b, lo, hi, K, N, out)
		return
	}
	var spare [16]float32
	var part [4][16]float32
	args := fargs{n: K}
	strip := func(b *float32, stride, j0, w int) {
		args.b, args.stride = b, stride*4
		for m := lo; m < hi; m += 4 {
			for r := range 4 {
				switch {
				case m+r >= hi:
					args.a[r], args.out[r] = &a[(hi-1)*K], &spare[0]
				case w < 16:
					args.a[r], args.out[r] = &a[(m+r)*K], &part[r][0]
				default:
					args.a[r], args.out[r] = &a[(m+r)*K], &out[(m+r)*N+j0]
				}
			}
			fkern4x16(&args)
			if w < 16 {
				for r := range min(4, hi-m) {
					copy(out[(m+r)*N+j0:(m+r)*N+j0+w], part[r][:])
				}
			}
		}
	}
	n0 := N &^ 15
	for j0 := 0; j0 < n0; j0 += 16 {
		strip(&b[j0], N, j0, 16)
	}
	if n0 < N {
		pad := make([]float32, K*16)
		for k := range K {
			copy(pad[k*16:k*16+16], b[k*N+n0:(k+1)*N])
		}
		strip(&pad[0], 16, n0, N-n0)
	}
}

func mulFloatPlain(a, b []float32, lo, hi, K, N int, out []float32) {
	for m := lo; m < hi; m++ {
		acc := out[m*N : (m+1)*N]
		clear(acc)
		for k, x := range a[m*K : (m+1)*K] {
			if x == 0 {
				continue
			}
			for j, y := range b[k*N : (k+1)*N] {
				acc[j] += x * y
			}
		}
	}
}

// arith is z = x op y over one run of n values; sx and sy are 1 where the
// input runs along and 0 where one value of it repeats.
func arith(op string, z, x, y []float32, sx, sy int) {
	n := len(z)
	i := 0
	if n16 := n / 16; simd && n16 > 0 {
		var kern func(z, x, y *float32, xinc, yinc, blocks int)
		switch op {
		case "Add":
			kern = vadd16
		case "Sub":
			kern = vsub16
		case "Mul":
			kern = vmul16
		case "Div":
			kern = vdiv16
		}
		if kern != nil {
			var bx, by [16]float32
			px, py := &x[0], &y[0]
			if sx == 0 {
				for k := range bx {
					bx[k] = x[0]
				}
				px = &bx[0]
			}
			if sy == 0 {
				for k := range by {
					by[k] = y[0]
				}
				py = &by[0]
			}
			kern(&z[0], px, py, sx*64, sy*64, n16)
			i = n16 * 16
		}
	}
	switch op {
	case "Add":
		for ; i < n; i++ {
			z[i] = x[i*sx] + y[i*sy]
		}
	case "Sub":
		for ; i < n; i++ {
			z[i] = x[i*sx] - y[i*sy]
		}
	case "Mul":
		for ; i < n; i++ {
			z[i] = x[i*sx] * y[i*sy]
		}
	case "Div":
		for ; i < n; i++ {
			z[i] = x[i*sx] / y[i*sy]
		}
	}
}

// valueRange is the least and the greatest of t and 0.
func valueRange(t []float32) (lo, hi float32) {
	if n := len(t) / 16; simd && n > 0 {
		lo, hi = vrange16(&t[0], n)
		t = t[n*16:]
	}
	for _, v := range t {
		lo, hi = min(lo, v), max(hi, v)
	}
	return lo, hi
}

func floats(z []float32, x []int32) {
	if n := len(x) / 16; simd && n > 0 {
		vfloat16(&z[0], &x[0], n)
		z, x = z[n*16:], x[n*16:]
	}
	for i, v := range x {
		z[i] = float32(v)
	}
}

// greatest is the greatest of x, -Inf for none.
func greatest(x []float32) float32 {
	m := float32(math.Inf(-1))
	if n := len(x) / 16; simd && n > 0 {
		m = vmax16(&x[0], n)
		x = x[n*16:]
	}
	for _, v := range x {
		m = max(m, v)
	}
	return m
}

// quotient divides y by s, each as a float64.
func quotient(y []float32, s float64) {
	if n := len(y) / 16; simd && n > 0 {
		vquot16(&y[0], s, n)
		y = y[n*16:]
	}
	for j, v := range y {
		y[j] = float32(float64(v) / s)
	}
}
