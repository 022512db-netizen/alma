package embedrun

import (
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
)

// both runs fn with the vector kernels and without.
func both(t testing.TB, fn func() any) (fast, plain any) {
	t.Helper()
	if !haveKernels {
		t.Skip("no vector kernels on this CPU")
	}
	defer func(v bool) { simd = v }(simd)
	simd = true
	fast = fn()
	simd = false
	return fast, fn()
}

func bits(v []float32) []uint32 {
	out := make([]uint32, len(v))
	for i, x := range v {
		out[i] = math.Float32bits(x)
	}
	return out
}

func randBytes(r *rand.Rand, n int) []byte {
	b := make([]byte, n)
	for i := range b {
		switch r.IntN(8) {
		case 0:
			b[i] = 0x80
		case 1:
			b[i] = 0x7f
		case 2:
			b[i] = 0xff
		case 3:
			b[i] = 0
		default:
			b[i] = byte(r.Uint32())
		}
	}
	return b
}

func randFloats(r *rand.Rand, n int) []float32 {
	f := make([]float32, n)
	for i := range f {
		switch r.IntN(10) {
		case 0:
			f[i] = 0
		case 1:
			f[i] = float32(r.IntN(600)-300) / 2 // a tie to round
		default:
			f[i] = float32(r.NormFloat64() * 3)
		}
	}
	return f
}

// The kernels give the plain loops' bits for every type, zero point and
// remainder of the shape.
func TestKernelMulInt(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	dims := []int{1, 2, 3, 4, 5, 7, 8, 15, 16, 17, 31, 32, 33, 48, 63, 64, 100, 384}
	pick := func() int { return dims[r.IntN(len(dims))] }
	for i := range 400 {
		M, K, N := pick(), pick(), pick()
		if i%40 == 0 {
			M, K, N = 64, 1536, 384 // enough work for several goroutines
		}
		as, bs := r.IntN(2) == 0, r.IntN(2) == 0
		a, b := randBytes(r, M*K), randBytes(r, K*N)
		azp := int32(r.IntN(256))
		if as {
			azp -= 128
		}
		bzp := make([]int32, N)
		switch r.IntN(3) {
		case 1:
			z := int32(r.IntN(256))
			for j := range bzp {
				bzp[j] = z
			}
		case 2:
			for j := range bzp {
				bzp[j] = int32(r.IntN(256)) - 128
			}
		}
		fast, plain := both(t, func() any {
			out := make([]int32, M*N)
			for j := range out {
				out[j] = -7 // a used buffer
			}
			mulInt(a, b, as, bs, azp, bzp, M, K, N, out)
			return out
		})
		if !slices.Equal(fast.([]int32), plain.([]int32)) {
			t.Fatalf("%dx%dx%d as=%v bs=%v azp=%d: kernels differ", M, K, N, as, bs, azp)
		}
		if i%10 == 0 { // and the plain loop is the definition
			m, j := r.IntN(M), r.IntN(N)
			var s int32
			for k := range K {
				x, y := int32(a[m*K+k]), int32(b[k*N+j])
				if as {
					x = int32(int8(x))
				}
				if bs {
					y = int32(int8(y))
				}
				s += (x - azp) * (y - bzp[j])
			}
			if got := plain.([]int32)[m*N+j]; got != s {
				t.Fatalf("plain [%d,%d] = %d, want %d", m, j, got, s)
			}
		}
	}
}

func TestKernelMulFloat(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	for range 300 {
		M, K, N := 1+r.IntN(40), 1+r.IntN(70), 1+r.IntN(70)
		a, b := randFloats(r, M*K), randFloats(r, K*N)
		fast, plain := both(t, func() any {
			out := make([]float32, M*N)
			for j := range out {
				out[j] = 9
			}
			for lo := 0; lo < M; lo += 12 {
				mulFloat(a, b, lo, min(M, lo+12), K, N, out)
			}
			return bits(out)
		})
		if !slices.Equal(fast.([]uint32), plain.([]uint32)) {
			t.Fatalf("%dx%dx%d: kernels differ", M, K, N)
		}
	}
}

func TestKernelSteps(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	f := func(shape ...int) *tensor {
		return &tensor{dt: dtFloat, shape: shape, f: randFloats(r, numel(shape))}
	}
	for n := range 100 {
		for _, op := range []string{"Add", "Sub", "Mul", "Div", "Pow"} {
			for _, p := range [][2]*tensor{
				{f(2, 3, n), f(2, 3, n)}, {f(2, 3, n), f(n)}, {f(2, 3, n), f()}, {f(1), f(3, n)},
				{f(2, 3, n), f(2, 3, 1)}, {f(2, 1, n), f(2, 3, 1)}, {f(2, 3, n), f(1, 3, 1)},
			} {
				if op == "Pow" {
					p[1] = &tensor{dt: dtFloat, shape: []int{}, f: []float32{2}}
				}
				fast, plain := both(t, func() any {
					o, err := elementwise(new(mem), op, p[0], p[1])
					if err != nil {
						t.Fatal(err)
					}
					return bits(o.f)
				})
				want := make([]uint32, len(fast.([]uint32)))
				shape, _ := bcastShape(p[0].shape, p[1].shape)
				bcastIndex(shape, p[0].shape, p[1].shape, func(o, i, j int) {
					x, y := p[0].f[i], p[1].f[j]
					want[o] = math.Float32bits(map[string]float32{"Add": x + y, "Sub": x - y, "Mul": x * y, "Div": x / y, "Pow": x * x}[op])
				})
				if !slices.Equal(fast.([]uint32), want) || !slices.Equal(plain.([]uint32), want) {
					t.Fatalf("%s of %v and %v differs", op, p[0].shape, p[1].shape)
				}
			}
		}
		x := f(n)
		if n%3 == 1 { // all of one sign
			for i, v := range x.f {
				x.f[i] = float32(math.Abs(float64(v)))
			}
		} else if n%3 == 2 {
			for i, v := range x.f {
				x.f[i] = -float32(math.Abs(float64(v)))
			}
		}
		fast, plain := both(t, func() any {
			q, err := dynQuant(new(mem), x)
			if err != nil {
				t.Fatal(err)
			}
			return append(slices.Clone(q[0].b), append(q[2].b, []byte(string(rune(math.Float32bits(q[1].f[0])>>12)))...)...)
		})
		if !slices.Equal(fast.([]byte), plain.([]byte)) {
			t.Fatalf("dynQuant of %d differs", n)
		}
		ints := make([]int32, n)
		for i := range ints {
			ints[i] = int32(r.Uint32())
		}
		fast, plain = both(t, func() any {
			z := make([]float32, n)
			floats(z, ints)
			return bits(z)
		})
		if !slices.Equal(fast.([]uint32), plain.([]uint32)) {
			t.Fatalf("floats of %d differs", n)
		}
	}
}

func TestPermute(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 8))
	for range 200 {
		rank := 1 + r.IntN(4)
		shape, perm := make([]int, rank), make([]int64, rank)
		for i, p := range r.Perm(rank) {
			shape[i], perm[i] = 1+r.IntN(5), int64(p)
		}
		in := &tensor{dt: dtFloat, shape: shape, f: randFloats(r, numel(shape))}
		out, err := transpose(new(mem), in, perm)
		if err != nil {
			t.Fatal(err)
		}
		src, dst := strides(shape), strides(out.shape)
		for o, v := range out.f {
			at := 0
			for d := range rank {
				at += o / dst[d] % out.shape[d] * src[perm[d]]
			}
			if in.f[at] != v {
				t.Fatalf("transpose of %v by %v", shape, perm)
			}
		}
	}
}

// A model gives the same bits with the kernels, without them, and on
// buffers other texts used before.
func TestKernelModels(t *testing.T) {
	ran := false
	for _, env := range []string{"ALMA_EMBEDRUN_E5_DIR", "ALMA_EMBEDRUN_MINILM_DIR", "ALMA_EMBEDRUN_PMINILM_DIR"} {
		dir := os.Getenv(env)
		if dir == "" {
			continue
		}
		ran = true
		m, err := Load(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, text := range []string{"a", "query: 今天的天气怎么样？", "The quick brown fox jumps over the lazy dog.",
			strings.Repeat("a longer passage, 混合语言, with numbers 12345. ", 9)} {
			fast, plain := both(t, func() any {
				v, err := m.Embed(text)
				if err != nil {
					t.Fatal(err)
				}
				return bits(v)
			})
			if !slices.Equal(fast.([]uint32), plain.([]uint32)) {
				t.Errorf("%s: %.20q differs", env, text)
			}
		}
	}
	if !ran {
		t.Skip("no model folder given")
	}
}
