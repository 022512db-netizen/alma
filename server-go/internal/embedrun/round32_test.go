package embedrun

import (
	"math"
	"math/rand/v2"
	"os"
	"runtime"
	"slices"
	"sync"
	"testing"
)

// eachFloat calls fn with every float32 bit pattern from lo to hi when
// ALMA_EMBEDRUN_ALL is set (about a minute), and with one in some hundreds
// otherwise.
func eachFloat(lo, hi uint32, fn func(v float32)) {
	step := uint64(997)
	if os.Getenv("ALMA_EMBEDRUN_ALL") != "" {
		step = 1
	}
	var wg sync.WaitGroup
	w := uint64(runtime.GOMAXPROCS(0))
	for k := range w {
		wg.Go(func() {
			for b := uint64(lo) + k*step; b <= uint64(hi); b += w * step {
				fn(math.Float32frombits(uint32(b)))
			}
		})
	}
	wg.Wait()
}

func same32(a, b float32) bool { return math.Float32bits(a) == math.Float32bits(b) || a != a && b != b }

func TestExp32(t *testing.T) {
	check := func(v float32) {
		if got, want := exp32(v), float32(math.Exp(float64(v))); !same32(got, want) {
			t.Errorf("exp32(%g) = %g, want %g", v, got, want)
		}
	}
	const sign = 1 << 31
	eachFloat(sign, sign|math.Float32bits(110), check)
	eachFloat(0, math.Float32bits(90), check)
	for _, v := range []float32{float32(math.Inf(1)), float32(math.Inf(-1)), float32(math.NaN()), -math.MaxFloat32, math.MaxFloat32, 0, float32(math.Copysign(0, -1))} {
		check(v)
	}
}

func TestErf32(t *testing.T) {
	check := func(v float32) {
		if got, want := erf32(v), float32(math.Erf(float64(v))); !same32(got, want) {
			t.Errorf("erf32(%g) = %g, want %g", v, got, want)
		}
	}
	eachFloat(0, math.Float32bits(7), func(v float32) { check(v); check(-v) })
	for _, v := range []float32{float32(math.Inf(1)), float32(math.Inf(-1)), float32(math.NaN()), math.MaxFloat32, float32(math.Copysign(0, -1))} {
		check(v)
	}
}

// The row functions give math.Exp's float32 for every length, the vector
// ones included.
func TestExps(t *testing.T) {
	r := rand.New(rand.NewPCG(9, 10))
	for n := range 300 {
		x := make([]float32, n)
		m := float32(r.NormFloat64())
		for i := range x {
			x[i] = m - float32(math.Exp(r.Float64()*30-20))
			switch r.IntN(20) {
			case 0:
				x[i] = m
			case 1:
				x[i] = float32(math.Inf(-1))
			case 2:
				x[i] = -math.MaxFloat32
			}
		}
		y, want := make([]float32, n), make([]float32, n)
		exps(y, x, m)
		for i, v := range x {
			want[i] = float32(math.Exp(float64(v - m)))
		}
		if !slices.Equal(bits(y), bits(want)) {
			t.Fatalf("exps of %d differs", n)
		}
		g := float32(math.Inf(-1))
		for _, v := range x {
			g = max(g, v)
		}
		if got := greatest(x); got != g {
			t.Fatalf("greatest of %d = %g, want %g", n, got, g)
		}
		s := 1 + r.Float64()*9
		for i, v := range y {
			want[i] = float32(float64(v) / s)
		}
		quotient(y, s)
		if !slices.Equal(bits(y), bits(want)) {
			t.Fatalf("quotient of %d differs", n)
		}
	}
	// and over the whole range the vector one sees
	eachFloat(1<<31, 1<<31|math.Float32bits(800), func(v float32) {
		var x, y [16]float32
		for i := range x {
			x[i] = v
		}
		exps(y[:], x[:], 0)
		if want := float32(math.Exp(float64(v))); y[0] != want || y[3] != want {
			t.Errorf("exps(%g) = %g, want %g", v, y[0], want)
		}
	})
}
