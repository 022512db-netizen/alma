package embedrun

import "sync"

// mem hands out the buffers of a run and takes back the ones no value reads
// any more. A graph makes a few hundred short-lived tensors of a few sizes;
// making each anew left over a gigabyte of garbage behind a long text.
//
// A buffer comes with whatever it held before, so an operator that asks for
// one writes all of it.
type mem struct {
	f freeList[float32]
	b freeList[byte]
	n freeList[int32]
}

// mems keeps buffers from one text to the next while texts keep coming;
// the garbage collector empties it when they stop.
var mems = sync.Pool{New: func() any { return new(mem) }}

// store is the buffer behind a tensor and its views, with the number of
// graph values that read it.
type store struct {
	refs int
	f    []float32
	b    []byte
	n    []int32
}

type freeList[T any] [][]T

// get is the smallest free buffer that holds n without wasting most of
// itself, or a new one.
func (l *freeList[T]) get(n int) []T {
	best := -1
	for i, s := range *l {
		if c := cap(s); c >= n && c/4 <= n && (best < 0 || c < cap((*l)[best])) {
			best = i
		}
	}
	if best < 0 {
		return make([]T, n)
	}
	s := (*l)[best]
	last := len(*l) - 1
	(*l)[best], (*l)[last] = (*l)[last], nil
	*l = (*l)[:last]
	return s[:n]
}

func (m *mem) floats(shape []int) *tensor {
	s := &store{f: m.f.get(numel(shape))}
	return &tensor{dt: dtFloat, shape: shape, f: s.f, own: s}
}

func (m *mem) bytes(dt int, shape []int) *tensor {
	s := &store{b: m.b.get(numel(shape))}
	return &tensor{dt: dt, shape: shape, b: s.b, own: s}
}

func (m *mem) int32s(shape []int) *tensor {
	s := &store{n: m.n.get(numel(shape))}
	return &tensor{dt: dtInt32, shape: shape, n: s.n, own: s}
}

// like is a new tensor of t's type.
func (m *mem) like(t *tensor, shape []int) *tensor {
	switch t.dt {
	case dtFloat:
		return m.floats(shape)
	case dtUint8, dtInt8:
		return m.bytes(t.dt, shape)
	case dtInt32:
		return m.int32s(shape)
	}
	return &tensor{dt: t.dt, shape: shape, i: make([]int64, numel(shape))}
}

// hold and drop count the graph values that are t.
func hold(t *tensor) {
	if t.own != nil {
		t.own.refs++
	}
}

func (m *mem) drop(t *tensor) {
	s := t.own
	if s == nil {
		return
	}
	if s.refs--; s.refs > 0 {
		return
	}
	if s.f != nil {
		m.f = append(m.f, s.f)
	}
	if s.b != nil {
		m.b = append(m.b, s.b)
	}
	if s.n != nil {
		m.n = append(m.n, s.n)
	}
	s.f, s.b, s.n = nil, nil, nil
}
