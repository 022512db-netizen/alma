package embedrun

import (
	"fmt"
	"runtime"
	"sync"
)

// tensor is one value: dt picks which slice holds the data (uint8 and int8
// share b).
type tensor struct {
	dt    int
	shape []int
	f     []float32
	b     []byte
	n     []int32
	i     []int64
	own   *store // the reusable buffer behind it, nil for one that is not
}

func numel(shape []int) int {
	n := 1
	for _, d := range shape {
		n *= d
	}
	return n
}

func (t *tensor) size() int {
	switch t.dt {
	case dtFloat:
		return len(t.f)
	case dtUint8, dtInt8:
		return len(t.b)
	case dtInt32:
		return len(t.n)
	case dtInt64:
		return len(t.i)
	}
	return -1
}

// view is t with another shape over the same data.
func (t *tensor) view(shape []int) *tensor {
	c := *t
	c.shape = shape
	return &c
}

// ints reads an integer tensor (a shape, axes, indices).
func (t *tensor) ints() ([]int64, error) {
	switch t.dt {
	case dtInt64:
		return t.i, nil
	case dtInt32:
		out := make([]int64, len(t.n))
		for i, v := range t.n {
			out[i] = int64(v)
		}
		return out, nil
	}
	return nil, fmt.Errorf("embedrun: integer tensor expected, got type %d", t.dt)
}

func pickT[T any](src []T, idx []int) []T {
	out := make([]T, len(idx))
	for j, k := range idx {
		out[j] = src[k]
	}
	return out
}

// pick builds a tensor of the given shape whose element j is t's flat
// element idx[j].
func pick(t *tensor, idx []int, shape []int) *tensor {
	o := &tensor{dt: t.dt, shape: shape}
	switch t.dt {
	case dtFloat:
		o.f = pickT(t.f, idx)
	case dtUint8, dtInt8:
		o.b = pickT(t.b, idx)
	case dtInt32:
		o.n = pickT(t.n, idx)
	case dtInt64:
		o.i = pickT(t.i, idx)
	}
	return o
}

// copyRun copies n elements of src, from its flat index at, to t's index o.
func (t *tensor) copyRun(o int, src *tensor, at, n int) {
	switch t.dt {
	case dtFloat:
		copy(t.f[o:o+n], src.f[at:at+n])
	case dtUint8, dtInt8:
		copy(t.b[o:o+n], src.b[at:at+n])
	case dtInt32:
		copy(t.n[o:o+n], src.n[at:at+n])
	case dtInt64:
		copy(t.i[o:o+n], src.i[at:at+n])
	}
}

func strides(shape []int) []int {
	s := make([]int, len(shape))
	m := 1
	for i := len(shape) - 1; i >= 0; i-- {
		s[i] = m
		m *= shape[i]
	}
	return s
}

// bcastShape is the numpy broadcast of a and b.
func bcastShape(a, b []int) ([]int, error) {
	n := max(len(a), len(b))
	out := make([]int, n)
	for i := range n {
		da, db := 1, 1
		if j := i - (n - len(a)); j >= 0 {
			da = a[j]
		}
		if j := i - (n - len(b)); j >= 0 {
			db = b[j]
		}
		switch {
		case da == db, db == 1:
			out[i] = da
		case da == 1:
			out[i] = db
		default:
			return nil, fmt.Errorf("embedrun: shapes %v and %v do not broadcast", a, b)
		}
	}
	return out, nil
}

// bcastStrides are in's strides seen from out's dims (0 where in repeats).
func bcastStrides(in, out []int) []int {
	s := make([]int, len(out))
	st := strides(in)
	off := len(out) - len(in)
	for i := range in {
		if in[i] != 1 {
			s[off+i] = st[i]
		}
	}
	return s
}

// bcastIndex walks out's elements and gives, for each, the flat index into
// two inputs broadcast to it.
func bcastIndex(out, a, b []int, fn func(o, ia, ib int)) {
	n := numel(out)
	if n == 0 {
		return
	}
	sa, sb := bcastStrides(a, out), bcastStrides(b, out)
	r := len(out)
	if r == 0 {
		fn(0, 0, 0)
		return
	}
	cnt := make([]int, r)
	ia, ib := 0, 0
	last := r - 1
	for o := 0; o < n; {
		for k := 0; k < out[last]; k++ {
			fn(o, ia+k*sa[last], ib+k*sb[last])
			o++
		}
		// carry into the outer dims
		for d := last - 1; d >= 0; d-- {
			cnt[d]++
			ia += sa[d]
			ib += sb[d]
			if cnt[d] < out[d] {
				break
			}
			ia -= sa[d] * out[d]
			ib -= sb[d] * out[d]
			cnt[d] = 0
		}
	}
}

// bcastRuns is bcastIndex a run at a time: fn gets the flat index of a run
// of n elements in out and in the two inputs, with sa and sb 1 where the
// input runs along with out and 0 where one element of it repeats.
func bcastRuns(out, a, b []int, fn func(o, ia, ib, n, sa, sb int)) {
	n := numel(out)
	if n == 0 {
		return
	}
	sa, sb := bcastStrides(a, out), bcastStrides(b, out)
	// the run is the last dims over which each input either runs or repeats
	run, r, ra, rb := 1, len(out), -1, -1
	for r > 0 {
		d := out[r-1]
		if d == 1 {
			r--
			continue
		}
		ka, kb := 0, 0
		if sa[r-1] != 0 {
			ka = 1
		}
		if sb[r-1] != 0 {
			kb = 1
		}
		if ra >= 0 && (ka != ra || kb != rb) {
			break
		}
		ra, rb = ka, kb
		run *= d
		r--
	}
	cnt := make([]int, r)
	ia, ib := 0, 0
	for o := 0; o < n; o += run {
		fn(o, ia, ib, run, max(ra, 0), max(rb, 0))
		for d := r - 1; d >= 0; d-- {
			cnt[d]++
			ia += sa[d]
			ib += sb[d]
			if cnt[d] < out[d] {
				break
			}
			ia -= sa[d] * out[d]
			ib -= sb[d] * out[d]
			cnt[d] = 0
		}
	}
}

// parFor runs fn over [0, n) in chunks on the CPUs.
func parFor(n, minChunk int, fn func(lo, hi int)) {
	w := min(runtime.GOMAXPROCS(0), max(1, n/max(1, minChunk)))
	if w <= 1 {
		fn(0, n)
		return
	}
	var wg sync.WaitGroup
	step := (n + w - 1) / w
	for lo := 0; lo < n; lo += step {
		hi := min(n, lo+step)
		wg.Add(1)
		go func() {
			defer wg.Done()
			fn(lo, hi)
		}()
	}
	wg.Wait()
}
