// Package embedrun runs a local embedding model in Go: the quantized ONNX
// BERT encoders Node's embedding worker (electron/workers/embedding.worker.ts,
// transformers.js with dtype q8) runs, read from the same cache files, so a
// query no longer needs Node's worker. It is a small interpreter for the ops
// those graphs use and the tokenizer transformers.js builds from
// tokenizer.json, mean pooling and L2 normalization as the
// feature-extraction pipeline applies them.
package embedrun

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// pb reads the protobuf wire format, the fields of onnx.proto it needs.
type pb struct {
	b []byte
	i int
}

var errPB = errors.New("embedrun: malformed model")

func (r *pb) more() bool { return r.i < len(r.b) }

func (r *pb) varint() (uint64, error) {
	var x uint64
	for s := 0; s < 64; s += 7 {
		if r.i >= len(r.b) {
			return 0, errPB
		}
		c := r.b[r.i]
		r.i++
		x |= uint64(c&0x7f) << s
		if c < 0x80 {
			return x, nil
		}
	}
	return 0, errPB
}

func (r *pb) key() (int, int, error) {
	k, err := r.varint()
	return int(k >> 3), int(k & 7), err
}

func (r *pb) bytes() ([]byte, error) {
	n, err := r.varint()
	if err != nil || n > uint64(len(r.b)-r.i) {
		return nil, errPB
	}
	b := r.b[r.i : r.i+int(n)]
	r.i += int(n)
	return b, nil
}

func (r *pb) fixed32() (uint32, error) {
	if r.i+4 > len(r.b) {
		return 0, errPB
	}
	v := binary.LittleEndian.Uint32(r.b[r.i:])
	r.i += 4
	return v, nil
}

func (r *pb) skip(wire int) error {
	switch wire {
	case 0:
		_, err := r.varint()
		return err
	case 1:
		if r.i+8 > len(r.b) {
			return errPB
		}
		r.i += 8
	case 2:
		_, err := r.bytes()
		return err
	case 5:
		_, err := r.fixed32()
		return err
	default:
		return errPB
	}
	return nil
}

// ints reads a repeated int64 field, packed or not.
func (r *pb) ints(wire int, dst []int64) ([]int64, error) {
	if wire == 0 {
		v, err := r.varint()
		return append(dst, int64(v)), err
	}
	b, err := r.bytes()
	if err != nil {
		return nil, err
	}
	p := &pb{b: b}
	for p.more() {
		v, err := p.varint()
		if err != nil {
			return nil, err
		}
		dst = append(dst, int64(v))
	}
	return dst, nil
}

// floats reads a repeated float field, packed or not.
func (r *pb) floats(wire int, dst []float32) ([]float32, error) {
	if wire == 5 {
		v, err := r.fixed32()
		return append(dst, math.Float32frombits(v)), err
	}
	b, err := r.bytes()
	if err != nil || len(b)%4 != 0 {
		return nil, errPB
	}
	for i := 0; i < len(b); i += 4 {
		dst = append(dst, math.Float32frombits(binary.LittleEndian.Uint32(b[i:])))
	}
	return dst, nil
}

type attr struct {
	f      float32
	i      int64
	ints   []int64
	floats []float32
	t      *tensor
}

type node struct {
	op      string
	in, out []string
	attrs   map[string]*attr
}

type graph struct {
	nodes   []*node
	inits   map[string]*tensor
	inputs  []string
	outputs []string
}

// parseModel reads a ModelProto's graph. With alias the initializers'
// 8-bit data stay slices of b, which must then outlive the graph and never
// change; everything else is decoded into copies.
func parseModel(b []byte, alias bool) (*graph, error) {
	r := &pb{b: b}
	for r.more() {
		f, w, err := r.key()
		if err != nil {
			return nil, err
		}
		if f == 7 && w == 2 {
			gb, err := r.bytes()
			if err != nil {
				return nil, err
			}
			return parseGraph(gb, alias)
		}
		if err := r.skip(w); err != nil {
			return nil, err
		}
	}
	return nil, errors.New("embedrun: no graph in the model")
}

func parseGraph(b []byte, alias bool) (*graph, error) {
	g := &graph{inits: map[string]*tensor{}}
	r := &pb{b: b}
	for r.more() {
		f, w, err := r.key()
		if err != nil {
			return nil, err
		}
		if w != 2 {
			if err := r.skip(w); err != nil {
				return nil, err
			}
			continue
		}
		sub, err := r.bytes()
		if err != nil {
			return nil, err
		}
		switch f {
		case 1:
			n, err := parseNode(sub)
			if err != nil {
				return nil, err
			}
			g.nodes = append(g.nodes, n)
		case 5:
			name, t, err := parseTensorIn(sub, alias)
			if err != nil {
				return nil, err
			}
			g.inits[name] = t
		case 11, 12:
			name, err := valueInfoName(sub)
			if err != nil {
				return nil, err
			}
			if f == 11 {
				g.inputs = append(g.inputs, name)
			} else {
				g.outputs = append(g.outputs, name)
			}
		}
	}
	return g, nil
}

func valueInfoName(b []byte) (string, error) {
	r := &pb{b: b}
	for r.more() {
		f, w, err := r.key()
		if err != nil {
			return "", err
		}
		if f == 1 && w == 2 {
			s, err := r.bytes()
			return string(s), err
		}
		if err := r.skip(w); err != nil {
			return "", err
		}
	}
	return "", errPB
}

func parseNode(b []byte) (*node, error) {
	n := &node{attrs: map[string]*attr{}}
	r := &pb{b: b}
	for r.more() {
		f, w, err := r.key()
		if err != nil {
			return nil, err
		}
		if w != 2 {
			if err := r.skip(w); err != nil {
				return nil, err
			}
			continue
		}
		s, err := r.bytes()
		if err != nil {
			return nil, err
		}
		switch f {
		case 1:
			n.in = append(n.in, string(s))
		case 2:
			n.out = append(n.out, string(s))
		case 4:
			n.op = string(s)
		case 5:
			name, a, err := parseAttr(s)
			if err != nil {
				return nil, err
			}
			n.attrs[name] = a
		}
	}
	return n, nil
}

func parseAttr(b []byte) (string, *attr, error) {
	a := &attr{}
	name := ""
	r := &pb{b: b}
	for r.more() {
		f, w, err := r.key()
		if err != nil {
			return "", nil, err
		}
		switch {
		case f == 1 && w == 2:
			s, err := r.bytes()
			if err != nil {
				return "", nil, err
			}
			name = string(s)
		case f == 2 && w == 5:
			v, err := r.fixed32()
			if err != nil {
				return "", nil, err
			}
			a.f = math.Float32frombits(v)
		case f == 3 && w == 0:
			v, err := r.varint()
			if err != nil {
				return "", nil, err
			}
			a.i = int64(v)
		case f == 5 && w == 2:
			s, err := r.bytes()
			if err != nil {
				return "", nil, err
			}
			if _, a.t, err = parseTensor(s); err != nil {
				return "", nil, err
			}
		case f == 7:
			if a.floats, err = r.floats(w, a.floats); err != nil {
				return "", nil, err
			}
		case f == 8:
			if a.ints, err = r.ints(w, a.ints); err != nil {
				return "", nil, err
			}
		default:
			if err := r.skip(w); err != nil {
				return "", nil, err
			}
		}
	}
	return name, a, nil
}

// ONNX TensorProto data types.
const (
	dtFloat = 1
	dtUint8 = 2
	dtInt8  = 3
	dtInt32 = 6
	dtInt64 = 7
	dtBool  = 9
)

func parseTensor(b []byte) (string, *tensor, error) { return parseTensorIn(b, false) }

// parseTensorIn reads a TensorProto. With alias, 8-bit raw data is a slice
// of b rather than a copy (b is a mapped model file); without, it is
// copied so b can be collected.
func parseTensorIn(b []byte, alias bool) (string, *tensor, error) {
	var dims, i64 []int64
	var f32 []float32
	var raw []byte
	dt, name := 0, ""
	r := &pb{b: b}
	for r.more() {
		f, w, err := r.key()
		if err != nil {
			return "", nil, err
		}
		switch f {
		case 1:
			if dims, err = r.ints(w, dims); err != nil {
				return "", nil, err
			}
		case 2:
			v, err := r.varint()
			if err != nil {
				return "", nil, err
			}
			dt = int(v)
		case 4:
			if f32, err = r.floats(w, f32); err != nil {
				return "", nil, err
			}
		case 5, 7:
			if i64, err = r.ints(w, i64); err != nil {
				return "", nil, err
			}
		case 8:
			s, err := r.bytes()
			if err != nil {
				return "", nil, err
			}
			name = string(s)
		case 9:
			if raw, err = r.bytes(); err != nil {
				return "", nil, err
			}
		case 13, 14:
			return "", nil, errors.New("embedrun: external tensor data")
		default:
			if err := r.skip(w); err != nil {
				return "", nil, err
			}
		}
	}
	shape := make([]int, len(dims))
	n := 1
	for i, d := range dims {
		shape[i] = int(d)
		n *= int(d)
	}
	t := &tensor{dt: dt, shape: shape}
	switch dt {
	case dtFloat:
		if raw != nil {
			if len(raw) != 4*n {
				return "", nil, errPB
			}
			t.f = make([]float32, n)
			for i := range t.f {
				t.f[i] = math.Float32frombits(binary.LittleEndian.Uint32(raw[4*i:]))
			}
		} else {
			t.f = f32
		}
	case dtUint8, dtInt8, dtBool:
		if dt == dtBool {
			if raw != nil {
				t.dt, t.i = dtInt64, make([]int64, len(raw))
				for i, v := range raw {
					t.i[i] = int64(v)
				}
			} else {
				t.dt, t.i = dtInt64, make([]int64, len(i64))
				for i, v := range i64 {
					t.i[i] = int64(byte(v))
				}
			}
		} else if raw != nil && alias {
			t.b = raw[:len(raw):len(raw)]
		} else if raw != nil {
			t.b = append([]byte(nil), raw...)
		} else {
			t.b = make([]byte, len(i64))
			for i, v := range i64 {
				t.b[i] = byte(v)
			}
		}
	case dtInt32:
		t.n = make([]int32, n)
		if raw != nil {
			if len(raw) != 4*n {
				return "", nil, errPB
			}
			for i := range t.n {
				t.n[i] = int32(binary.LittleEndian.Uint32(raw[4*i:]))
			}
		} else {
			for i, v := range i64 {
				t.n[i] = int32(v)
			}
		}
	case dtInt64:
		if raw != nil {
			if len(raw) != 8*n {
				return "", nil, errPB
			}
			t.i = make([]int64, n)
			for i := range t.i {
				t.i[i] = int64(binary.LittleEndian.Uint64(raw[8*i:]))
			}
		} else {
			t.i = i64
		}
	default:
		return "", nil, fmt.Errorf("embedrun: tensor %s: data type %d", name, dt)
	}
	if t.size() != n {
		return "", nil, fmt.Errorf("embedrun: tensor %s: %d values for shape %v", name, t.size(), shape)
	}
	return name, t, nil
}
