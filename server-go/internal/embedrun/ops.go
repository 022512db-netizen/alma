package embedrun

import (
	"fmt"
	"math"
	"slices"
)

func (n *node) attrInt(name string, def int64) int64 {
	if a, ok := n.attrs[name]; ok {
		return a.i
	}
	return def
}

func (n *node) attrInts(name string) []int64 {
	if a, ok := n.attrs[name]; ok {
		return a.ints
	}
	return nil
}

func normAxis(a int64, rank int) (int, error) {
	if a < 0 {
		a += int64(rank)
	}
	if a < 0 || a >= int64(rank) {
		return 0, fmt.Errorf("embedrun: axis %d out of range for rank %d", a, rank)
	}
	return int(a), nil
}

// exec runs one node on its inputs (nil for an omitted optional input).
func exec(m *mem, n *node, in []*tensor) ([]*tensor, error) {
	need := func(k int) error {
		if len(in) < k {
			return fmt.Errorf("embedrun: %s needs %d inputs", n.op, k)
		}
		for i := range k {
			if in[i] == nil {
				return fmt.Errorf("embedrun: %s: input %d missing", n.op, i)
			}
		}
		return nil
	}
	one := func(t *tensor, err error) ([]*tensor, error) {
		if err != nil {
			return nil, err
		}
		return []*tensor{t}, nil
	}
	switch n.op {
	case "Add", "Sub", "Mul", "Div", "Pow":
		if err := need(2); err != nil {
			return nil, err
		}
		return one(elementwise(m, n.op, in[0], in[1]))
	case "Sqrt", "Erf":
		if err := need(1); err != nil {
			return nil, err
		}
		return one(unary(m, n.op, in[0]))
	case "Shape":
		if err := need(1); err != nil {
			return nil, err
		}
		s := make([]int64, len(in[0].shape))
		for i, d := range in[0].shape {
			s[i] = int64(d)
		}
		return one(&tensor{dt: dtInt64, shape: []int{len(s)}, i: s}, nil)
	case "Unsqueeze":
		if err := need(1); err != nil {
			return nil, err
		}
		axes := n.attrInts("axes")
		if len(in) > 1 && in[1] != nil {
			v, err := in[1].ints()
			if err != nil {
				return nil, err
			}
			axes = v
		}
		return one(unsqueeze(in[0], axes))
	case "Gather":
		if err := need(2); err != nil {
			return nil, err
		}
		return one(gather(m, in[0], in[1], n.attrInt("axis", 0)))
	case "DequantizeLinear":
		if err := need(2); err != nil {
			return nil, err
		}
		var zp *tensor
		if len(in) > 2 {
			zp = in[2]
		}
		return one(dequantize(m, in[0], in[1], zp, n.attrInt("axis", 1)))
	case "Cast":
		if err := need(1); err != nil {
			return nil, err
		}
		return one(cast(m, in[0], int(n.attrInt("to", 0))))
	case "Slice":
		if err := need(3); err != nil {
			return nil, err
		}
		return one(slice(in))
	case "ReduceMean":
		if err := need(1); err != nil {
			return nil, err
		}
		return one(reduceMean(in[0], n.attrInts("axes"), n.attrInt("keepdims", 1) != 0))
	case "DynamicQuantizeLinear":
		if err := need(1); err != nil {
			return nil, err
		}
		return dynQuant(m, in[0])
	case "MatMulInteger":
		if err := need(2); err != nil {
			return nil, err
		}
		var az, bz *tensor
		if len(in) > 2 {
			az = in[2]
		}
		if len(in) > 3 {
			bz = in[3]
		}
		return one(matMulInteger(m, in[0], in[1], az, bz))
	case "MatMul":
		if err := need(2); err != nil {
			return nil, err
		}
		return one(matMul(m, in[0], in[1]))
	case "Concat":
		if err := need(len(in)); err != nil {
			return nil, err
		}
		return one(concat(in, n.attrInt("axis", 0)))
	case "Reshape":
		if err := need(2); err != nil {
			return nil, err
		}
		return one(reshape(in[0], in[1], n.attrInt("allowzero", 0) != 0))
	case "Transpose":
		if err := need(1); err != nil {
			return nil, err
		}
		return one(transpose(m, in[0], n.attrInts("perm")))
	case "Softmax":
		if err := need(1); err != nil {
			return nil, err
		}
		return one(softmax(m, in[0], n.attrInt("axis", -1)))
	}
	return nil, fmt.Errorf("embedrun: unsupported op %s", n.op)
}

func elementwise(m *mem, op string, a, b *tensor) (*tensor, error) {
	if a.dt != b.dt {
		return nil, fmt.Errorf("embedrun: %s of types %d and %d", op, a.dt, b.dt)
	}
	shape, err := bcastShape(a.shape, b.shape)
	if err != nil {
		return nil, err
	}
	switch a.dt {
	case dtFloat:
		out := m.floats(shape)
		x, y, z := a.f, b.f, out.f
		if op == "Pow" {
			bcastIndex(shape, a.shape, b.shape, func(o, ia, ib int) {
				if e := y[ib]; e == 2 {
					z[o] = x[ia] * x[ia]
				} else {
					z[o] = float32(math.Pow(float64(x[ia]), float64(e)))
				}
			})
			return out, nil
		}
		bcastRuns(shape, a.shape, b.shape, func(o, ia, ib, n, sa, sb int) {
			arith(op, z[o:o+n], x[ia:], y[ib:], sa, sb)
		})
		return out, nil
	case dtInt64:
		out := &tensor{dt: a.dt, shape: shape, i: make([]int64, numel(shape))}
		x, y, z := a.i, b.i, out.i
		var fn func(o, ia, ib int)
		switch op {
		case "Add":
			fn = func(o, ia, ib int) { z[o] = x[ia] + y[ib] }
		case "Sub":
			fn = func(o, ia, ib int) { z[o] = x[ia] - y[ib] }
		case "Mul":
			fn = func(o, ia, ib int) { z[o] = x[ia] * y[ib] }
		case "Div":
			fn = func(o, ia, ib int) {
				if y[ib] != 0 {
					z[o] = x[ia] / y[ib]
				}
			}
		default:
			return nil, fmt.Errorf("embedrun: integer %s", op)
		}
		bcastIndex(shape, a.shape, b.shape, fn)
		return out, nil
	}
	return nil, fmt.Errorf("embedrun: %s of type %d", op, a.dt)
}

func unary(m *mem, op string, a *tensor) (*tensor, error) {
	if a.dt != dtFloat {
		return nil, fmt.Errorf("embedrun: %s of type %d", op, a.dt)
	}
	out := m.floats(a.shape)
	if op == "Sqrt" {
		for i, v := range a.f {
			out.f[i] = float32(math.Sqrt(float64(v)))
		}
		return out, nil
	}
	for i, v := range a.f {
		out.f[i] = erf32(v)
	}
	return out, nil
}

func unsqueeze(t *tensor, axes []int64) (*tensor, error) {
	r := len(t.shape) + len(axes)
	ins := make([]bool, r)
	for _, a := range axes {
		ax, err := normAxis(a, r)
		if err != nil {
			return nil, err
		}
		ins[ax] = true
	}
	shape := make([]int, 0, r)
	j := 0
	for i := range r {
		if ins[i] {
			shape = append(shape, 1)
		} else {
			if j >= len(t.shape) {
				return nil, fmt.Errorf("embedrun: Unsqueeze axes %v", axes)
			}
			shape = append(shape, t.shape[j])
			j++
		}
	}
	return t.view(shape), nil
}

func gather(m *mem, data, idxT *tensor, axis64 int64) (*tensor, error) {
	axis, err := normAxis(axis64, len(data.shape))
	if err != nil {
		return nil, err
	}
	idx, err := idxT.ints()
	if err != nil {
		return nil, err
	}
	dim := data.shape[axis]
	outer, inner := numel(data.shape[:axis]), numel(data.shape[axis+1:])
	shape := slices.Concat(data.shape[:axis], idxT.shape, data.shape[axis+1:])
	out := m.like(data, shape)
	at := 0
	for o := range outer {
		for _, k := range idx {
			if k < 0 {
				k += int64(dim)
			}
			if k < 0 || k >= int64(dim) {
				return nil, fmt.Errorf("embedrun: Gather index %d out of range %d", k, dim)
			}
			out.copyRun(at, data, (o*dim+int(k))*inner, inner)
			at += inner
		}
	}
	return out, nil
}

func dequantize(m *mem, x, scale, zp *tensor, axis64 int64) (*tensor, error) {
	if (x.dt != dtUint8 && x.dt != dtInt8) || scale.dt != dtFloat {
		return nil, fmt.Errorf("embedrun: DequantizeLinear of type %d", x.dt)
	}
	val := func(t *tensor, i int) int32 {
		if t.dt == dtInt8 {
			return int32(int8(t.b[i]))
		}
		return int32(t.b[i])
	}
	out := m.floats(x.shape)
	per, inner := 1, 1
	if len(scale.f) != 1 {
		axis, err := normAxis(axis64, len(x.shape))
		if err != nil {
			return nil, err
		}
		per, inner = x.shape[axis], numel(x.shape[axis+1:])
		if len(scale.f) != per {
			return nil, fmt.Errorf("embedrun: DequantizeLinear scale of %d for axis %d", len(scale.f), per)
		}
	}
	if per == 1 {
		// one scale: 256 possible values
		var z int32
		if zp != nil {
			z = val(zp, 0)
		}
		var tab [256]float32
		for v := range tab {
			q := int32(v)
			if x.dt == dtInt8 {
				q = int32(int8(v))
			}
			tab[v] = float32(q-z) * scale.f[0]
		}
		for i, v := range x.b {
			out.f[i] = tab[v]
		}
		return out, nil
	}
	for i := range x.b {
		c := 0
		if per > 1 {
			c = (i / inner) % per
		}
		var z int32
		if zp != nil {
			z = val(zp, c)
		}
		out.f[i] = float32(val(x, i)-z) * scale.f[c]
	}
	return out, nil
}

func cast(m *mem, t *tensor, to int) (*tensor, error) {
	if t.dt == to {
		return t, nil
	}
	if t.dt == dtInt32 && to == dtFloat {
		out := m.floats(t.shape)
		floats(out.f, t.n)
		return out, nil
	}
	n := t.size()
	get := func(i int) float64 {
		switch t.dt {
		case dtFloat:
			return float64(t.f[i])
		case dtUint8:
			return float64(t.b[i])
		case dtInt8:
			return float64(int8(t.b[i]))
		case dtInt32:
			return float64(t.n[i])
		}
		return float64(t.i[i])
	}
	out := &tensor{dt: to, shape: t.shape}
	switch to {
	case dtFloat:
		out.f = make([]float32, n)
		for i := range n {
			if t.dt == dtInt64 {
				out.f[i] = float32(t.i[i])
			} else {
				out.f[i] = float32(get(i))
			}
		}
	case dtInt64:
		out.i = make([]int64, n)
		for i := range n {
			if t.dt == dtInt64 {
				out.i[i] = t.i[i]
			} else {
				out.i[i] = int64(get(i))
			}
		}
	case dtInt32:
		out.n = make([]int32, n)
		for i := range n {
			out.n[i] = int32(get(i))
		}
	default:
		return nil, fmt.Errorf("embedrun: Cast to type %d", to)
	}
	return out, nil
}

func clampIdx(v, lo, hi int64) int64 { return min(max(v, lo), hi) }

// slice is Slice from opset 10 on: data, starts, ends[, axes[, steps]].
func slice(in []*tensor) (*tensor, error) {
	data := in[0]
	r := len(data.shape)
	starts, err := in[1].ints()
	if err != nil {
		return nil, err
	}
	ends, err := in[2].ints()
	if err != nil {
		return nil, err
	}
	axes := make([]int64, len(starts))
	for i := range axes {
		axes[i] = int64(i)
	}
	if len(in) > 3 && in[3] != nil {
		if axes, err = in[3].ints(); err != nil {
			return nil, err
		}
	}
	steps := make([]int64, len(starts))
	for i := range steps {
		steps[i] = 1
	}
	if len(in) > 4 && in[4] != nil {
		if steps, err = in[4].ints(); err != nil {
			return nil, err
		}
	}
	if len(ends) != len(starts) || len(axes) != len(starts) || len(steps) != len(starts) {
		return nil, fmt.Errorf("embedrun: Slice arguments of different lengths")
	}
	st, step, cnt := make([]int64, r), make([]int64, r), make([]int, r)
	for i := range r {
		step[i], cnt[i] = 1, data.shape[i]
	}
	for k, a := range axes {
		ax, err := normAxis(a, r)
		if err != nil {
			return nil, err
		}
		d := int64(data.shape[ax])
		s, e, p := starts[k], ends[k], steps[k]
		if p == 0 {
			return nil, fmt.Errorf("embedrun: Slice step 0")
		}
		if s < 0 {
			s += d
		}
		if e < 0 {
			e += d
		}
		var c int64
		if p > 0 {
			s, e = clampIdx(s, 0, d), clampIdx(e, 0, d)
			c = (e - s + p - 1) / p
		} else {
			s, e = clampIdx(s, 0, d-1), clampIdx(e, -1, d-1)
			c = (s - e - p - 1) / -p
		}
		st[ax], step[ax], cnt[ax] = s, p, int(max(c, 0))
	}
	src := strides(data.shape)
	pos := make([]int, 0, numel(cnt))
	idx := make([]int, r)
	var walk func(d, off int)
	walk = func(d, off int) {
		if d == r {
			pos = append(pos, off)
			return
		}
		for idx[d] = 0; idx[d] < cnt[d]; idx[d]++ {
			walk(d+1, off+int(st[d]+int64(idx[d])*step[d])*src[d])
		}
	}
	walk(0, 0)
	return pick(data, pos, cnt), nil
}

func reduceMean(t *tensor, axes []int64, keep bool) (*tensor, error) {
	if t.dt != dtFloat {
		return nil, fmt.Errorf("embedrun: ReduceMean of type %d", t.dt)
	}
	r := len(t.shape)
	if len(axes) == 0 {
		for i := range r {
			axes = append(axes, int64(i))
		}
	}
	red := make([]bool, r)
	for _, a := range axes {
		ax, err := normAxis(a, r)
		if err != nil {
			return nil, err
		}
		red[ax] = true
	}
	cur := t
	for ax := r - 1; ax >= 0; ax-- {
		if !red[ax] {
			continue
		}
		outer, dim, inner := numel(cur.shape[:ax]), cur.shape[ax], numel(cur.shape[ax+1:])
		shape := slices.Clone(cur.shape)
		shape[ax] = 1
		out := &tensor{dt: dtFloat, shape: shape, f: make([]float32, outer*inner)}
		for o := range outer {
			for j := range inner {
				var s float64
				for k := range dim {
					s += float64(cur.f[(o*dim+k)*inner+j])
				}
				out.f[o*inner+j] = float32(s / float64(dim))
			}
		}
		cur = out
	}
	if !keep {
		shape := []int{}
		for i, d := range cur.shape {
			if !red[i] {
				shape = append(shape, d)
			}
		}
		cur = cur.view(shape)
	}
	return cur, nil
}

// dynQuant is DynamicQuantizeLinear as onnxruntime computes it: the range
// always holds 0, the zero point and each value round half to even.
func dynQuant(m *mem, t *tensor) ([]*tensor, error) {
	if t.dt != dtFloat {
		return nil, fmt.Errorf("embedrun: DynamicQuantizeLinear of type %d", t.dt)
	}
	lo, hi := valueRange(t.f)
	scale := float32(1)
	if hi != lo {
		scale = float32((hi - lo) / 255)
	}
	zpf := float32(0 - float32(lo/scale))
	zp := float32(math.RoundToEven(float64(min(max(zpf, 0), 255))))
	out := m.bytes(dtUint8, t.shape)
	x, q := t.f, out.b
	if n := len(x) / 16; simd && n > 0 {
		vquant16(&q[0], &x[0], scale, int32(zp), n)
		x, q = x[n*16:], q[n*16:]
	}
	for i, v := range x {
		x := float32(math.RoundToEven(float64(float32(v/scale)))) + zp
		q[i] = byte(min(max(x, 0), 255))
	}
	return []*tensor{
		out,
		{dt: dtFloat, shape: []int{}, f: []float32{scale}},
		{dt: dtUint8, shape: []int{}, b: []byte{byte(zp)}},
	}, nil
}

// matMulInteger is A (uint8 or int8, [..., M, K]) times a 2-D B ([K, N]),
// each less its zero point, accumulated in int32.
func matMulInteger(m *mem, a, b, az, bz *tensor) (*tensor, error) {
	if (a.dt != dtUint8 && a.dt != dtInt8) || (b.dt != dtUint8 && b.dt != dtInt8) || len(b.shape) != 2 || len(a.shape) < 2 {
		return nil, fmt.Errorf("embedrun: MatMulInteger of %v and %v", a.shape, b.shape)
	}
	K, N := b.shape[0], b.shape[1]
	if a.shape[len(a.shape)-1] != K {
		return nil, fmt.Errorf("embedrun: MatMulInteger of %v and %v", a.shape, b.shape)
	}
	M := numel(a.shape) / K
	val := func(t *tensor, i int) int32 {
		if t.dt == dtInt8 {
			return int32(int8(t.b[i]))
		}
		return int32(t.b[i])
	}
	var azp int32
	if az != nil {
		azp = val(az, 0)
	}
	bzp := make([]int32, N)
	if bz != nil {
		for j := range N {
			if len(bz.b) == 1 {
				bzp[j] = val(bz, 0)
			} else {
				bzp[j] = val(bz, j)
			}
		}
	}
	out := m.int32s(append(slices.Clone(a.shape[:len(a.shape)-1]), N))
	mulInt(a.b, b.b, a.dt == dtInt8, b.dt == dtInt8, azp, bzp, M, K, N, out.n)
	return out, nil
}

// matMul is a float MatMul of two tensors of rank 2 or more whose batch
// dims broadcast.
func matMul(m *mem, a, b *tensor) (*tensor, error) {
	if a.dt != dtFloat || b.dt != dtFloat || len(a.shape) < 2 || len(b.shape) < 2 {
		return nil, fmt.Errorf("embedrun: MatMul of %v and %v", a.shape, b.shape)
	}
	ra, rb := len(a.shape), len(b.shape)
	M, K, N := a.shape[ra-2], a.shape[ra-1], b.shape[rb-1]
	if b.shape[rb-2] != K {
		return nil, fmt.Errorf("embedrun: MatMul of %v and %v", a.shape, b.shape)
	}
	batch, err := bcastShape(a.shape[:ra-2], b.shape[:rb-2])
	if err != nil {
		return nil, err
	}
	nb := numel(batch)
	ia, ib := make([]int, nb), make([]int, nb)
	bcastIndex(batch, a.shape[:ra-2], b.shape[:rb-2], func(o, x, y int) { ia[o], ib[o] = x, y })
	out := m.floats(append(slices.Clone(batch), M, N))
	// in fours of rows, which is what the kernel takes at once
	blocks := (M + 3) / 4
	parFor(nb*blocks, chunk(4*K*N), func(lo, hi int) {
		for lo < hi {
			bi, r := lo/blocks, lo%blocks
			n := min(hi-lo, blocks-r)
			mulFloat(a.f[ia[bi]*M*K:(ia[bi]+1)*M*K], b.f[ib[bi]*K*N:(ib[bi]+1)*K*N],
				r*4, min((r+n)*4, M), K, N, out.f[bi*M*N:(bi+1)*M*N])
			lo += n
		}
	})
	return out, nil
}

func concat(in []*tensor, axis64 int64) (*tensor, error) {
	r := len(in[0].shape)
	axis, err := normAxis(axis64, r)
	if err != nil {
		return nil, err
	}
	shape := slices.Clone(in[0].shape)
	shape[axis] = 0
	for _, t := range in {
		if t.dt != in[0].dt || len(t.shape) != r {
			return nil, fmt.Errorf("embedrun: Concat of unlike tensors")
		}
		shape[axis] += t.shape[axis]
	}
	outer := numel(shape[:axis])
	out := &tensor{dt: in[0].dt, shape: shape}
	for o := range outer {
		for _, t := range in {
			blk := numel(t.shape[axis:])
			lo, hi := o*blk, (o+1)*blk
			switch t.dt {
			case dtFloat:
				out.f = append(out.f, t.f[lo:hi]...)
			case dtUint8, dtInt8:
				out.b = append(out.b, t.b[lo:hi]...)
			case dtInt32:
				out.n = append(out.n, t.n[lo:hi]...)
			case dtInt64:
				out.i = append(out.i, t.i[lo:hi]...)
			}
		}
	}
	return out, nil
}

func reshape(t, shapeT *tensor, allowZero bool) (*tensor, error) {
	want, err := shapeT.ints()
	if err != nil {
		return nil, err
	}
	shape := make([]int, len(want))
	infer, known := -1, 1
	for i, d := range want {
		switch {
		case d == 0 && !allowZero:
			if i >= len(t.shape) {
				return nil, fmt.Errorf("embedrun: Reshape %v to %v", t.shape, want)
			}
			shape[i] = t.shape[i]
		case d == -1:
			if infer >= 0 {
				return nil, fmt.Errorf("embedrun: Reshape %v to %v", t.shape, want)
			}
			infer = i
			continue
		case d < 0:
			return nil, fmt.Errorf("embedrun: Reshape %v to %v", t.shape, want)
		default:
			shape[i] = int(d)
		}
		known *= shape[i]
	}
	total := numel(t.shape)
	if infer >= 0 {
		if known == 0 || total%known != 0 {
			return nil, fmt.Errorf("embedrun: Reshape %v to %v", t.shape, want)
		}
		shape[infer] = total / known
	} else if known != total {
		return nil, fmt.Errorf("embedrun: Reshape %v to %v", t.shape, want)
	}
	return t.view(shape), nil
}

func transpose(m *mem, t *tensor, perm []int64) (*tensor, error) {
	r := len(t.shape)
	p := make([]int, r)
	if len(perm) == 0 {
		for i := range r {
			p[i] = r - 1 - i
		}
	} else {
		if len(perm) != r {
			return nil, fmt.Errorf("embedrun: Transpose perm %v for rank %d", perm, r)
		}
		for i, v := range perm {
			p[i] = int(v)
		}
	}
	shape := make([]int, r)
	src := strides(t.shape)
	ps := make([]int, r)
	for i, ax := range p {
		if ax < 0 || ax >= r {
			return nil, fmt.Errorf("embedrun: Transpose perm %v", perm)
		}
		shape[i], ps[i] = t.shape[ax], src[ax]
	}
	out := m.like(t, shape)
	switch t.dt {
	case dtFloat:
		permute(out.f, t.f, shape, ps)
	case dtUint8, dtInt8:
		permute(out.b, t.b, shape, ps)
	case dtInt32:
		permute(out.n, t.n, shape, ps)
	case dtInt64:
		permute(out.i, t.i, shape, ps)
	}
	return out, nil
}

// permute fills dst, of the given shape, from src, where a step along dim d
// is step[d] elements.
func permute[T any](dst, src []T, shape, step []int) {
	if len(dst) == 0 {
		return
	}
	// the last dims that stay together are copied as one run
	run, r := 1, len(shape)
	for r > 0 && (shape[r-1] == 1 || step[r-1] == run) {
		run *= shape[r-1]
		r--
	}
	if r == 0 {
		copy(dst, src)
		return
	}
	last, st := shape[r-1], step[r-1]
	cnt := make([]int, r)
	off := 0
	for o := 0; o < len(dst); {
		if run == 1 {
			row := dst[o : o+last]
			for j := range row {
				row[j] = src[off+j*st]
			}
			o += last
		} else {
			for j := range last {
				copy(dst[o:o+run], src[off+j*st:])
				o += run
			}
		}
		for d := r - 2; d >= 0; d-- {
			cnt[d]++
			off += step[d]
			if cnt[d] < shape[d] {
				break
			}
			off -= step[d] * shape[d]
			cnt[d] = 0
		}
	}
}

// softmax normalizes over the last axis, the one axis these graphs use (for
// it, opset 11 and 13 agree).
func softmax(m *mem, t *tensor, axis64 int64) (*tensor, error) {
	axis, err := normAxis(axis64, len(t.shape))
	if err != nil || t.dt != dtFloat || axis != len(t.shape)-1 {
		return nil, fmt.Errorf("embedrun: Softmax over axis %d of %v", axis64, t.shape)
	}
	d := t.shape[axis]
	out := m.floats(t.shape)
	rows := len(t.f) / max(d, 1)
	parFor(rows, max(1, 1<<16/max(d, 1)), func(lo, hi int) {
		for r := lo; r < hi; r++ {
			x, y := t.f[r*d:(r+1)*d], out.f[r*d:(r+1)*d]
			exps(y, x, greatest(x))
		}
		// The values are summed in order; four rows at once, which do not
		// wait for one another.
		for r := lo; r < hi; r += 4 {
			var s [4]float64
			if r+4 <= hi {
				y0, y1, y2, y3 := out.f[r*d:(r+1)*d], out.f[(r+1)*d:(r+2)*d], out.f[(r+2)*d:(r+3)*d], out.f[(r+3)*d:(r+4)*d]
				var s0, s1, s2, s3 float64
				for j, v := range y0 {
					s0 += float64(v)
					s1 += float64(y1[j])
					s2 += float64(y2[j])
					s3 += float64(y3[j])
				}
				s = [4]float64{s0, s1, s2, s3}
			} else {
				for i := r; i < hi; i++ {
					for _, v := range out.f[i*d : (i+1)*d] {
						s[i-r] += float64(v)
					}
				}
			}
			for i := r; i < min(r+4, hi); i++ {
				quotient(out.f[i*d:(i+1)*d], s[i-r])
			}
		}
	})
	return out, nil
}
