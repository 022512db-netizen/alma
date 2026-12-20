package jsonx

import (
	"math/rand"
	"slices"
	"sort"
	"strconv"
	"testing"
)

// refObject is the map-backed Object this package used to have: the model
// the slice-backed one must match operation for operation.
type refObject struct {
	idx, keys []string
	m         map[string]any
}

func (o *refObject) set(k string, v any) {
	if _, ok := o.m[k]; !ok {
		if n, isIdx := arrayIndex(k); isIdx {
			i := sort.Search(len(o.idx), func(i int) bool { m, _ := arrayIndex(o.idx[i]); return m >= n })
			o.idx = slices.Insert(o.idx, i, k)
		} else {
			o.keys = append(o.keys, k)
		}
	}
	o.m[k] = v
}

func (o *refObject) del(k string) {
	if _, ok := o.m[k]; !ok {
		return
	}
	delete(o.m, k)
	if _, isIdx := arrayIndex(k); isIdx {
		o.idx = slices.DeleteFunc(o.idx, func(s string) bool { return s == k })
	} else {
		o.keys = slices.DeleteFunc(o.keys, func(s string) bool { return s == k })
	}
}

func TestObjectMatchesMapModel(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	pool := []string{"0", "1", "2", "10", "007", "-1", "4294967294", "4294967295", "", "a", "b", "id", "role"}
	for i := range 40 {
		pool = append(pool, "k"+strconv.Itoa(i), strconv.Itoa(100+i*3))
	}
	for round := range 400 {
		o, ref := NewObject(), &refObject{m: map[string]any{}}
		n := 1 + r.Intn(60)
		for step := range n * 3 {
			k := pool[r.Intn(min(len(pool), 4+round%len(pool)))]
			switch r.Intn(10) {
			case 0, 1:
				o.Delete(k)
				ref.del(k)
			case 2:
				o = o.Clone()
			default:
				v := float64(step)
				o.Set(k, v)
				ref.set(k, v)
			}
			if got, want := o.Keys(), append(append([]string{}, ref.idx...), ref.keys...); !slices.Equal(got, want) {
				t.Fatalf("round %d step %d: keys %q, want %q", round, step, got, want)
			}
			if o.Len() != len(ref.m) {
				t.Fatalf("len %d, want %d", o.Len(), len(ref.m))
			}
			for _, pk := range pool {
				gv, gok := o.Get(pk)
				wv, wok := ref.m[pk]
				if gok != wok || gv != wv || o.Has(pk) != wok || o.Val(pk) != wv {
					t.Fatalf("round %d step %d: %q = %v,%v want %v,%v", round, step, pk, gv, gok, wv, wok)
				}
			}
		}
	}
}

func TestDeepCloneCopiesNested(t *testing.T) {
	v, _ := Parse([]byte(`{"a":{"b":[1,{"c":2}]},"1":3}`))
	c := DeepClone(v).(*Object)
	c.Val("a").(*Object).Set("b", "x")
	c.Set("1", 9)
	if got := string(Marshal(v)); got != `{"1":3,"a":{"b":[1,{"c":2}]}}` {
		t.Fatal(got)
	}
	if got := string(Marshal(c)); got != `{"1":9,"a":{"b":"x"}}` {
		t.Fatal(got)
	}
}

// TestAssignIsCloneThenSet: Assign(o, more) is o.Clone() with each of
// more's keys Set, small and indexed objects, array-index keys and all.
func TestAssignIsCloneThenSet(t *testing.T) {
	mk := func(keys ...string) *Object {
		o := NewObject()
		for i, k := range keys {
			o.Set(k, float64(i))
		}
		return o
	}
	var big []string
	for i := 0; i < 2*indexAfter; i++ {
		big = append(big, "k"+strconv.Itoa(i))
	}
	bases := []*Object{mk(), mk("a", "b"), mk("2", "a", "0"), mk(big...)}
	mores := []*Object{mk(), mk("b"), mk("c", "a"), mk("1", "z"), mk("k3", "new", "k29", "k63"), mk(append([]string{"x"}, big...)...)}
	for i, o := range bases {
		for j, more := range mores {
			want := o.Clone()
			for _, k := range more.Keys() {
				want.Set(k, more.Val(k))
			}
			before := MarshalString(o)
			got := Assign(o, more)
			if MarshalString(got) != MarshalString(want) {
				t.Errorf("%d,%d: got %s want %s", i, j, MarshalString(got), MarshalString(want))
			}
			if MarshalString(o) != before {
				t.Errorf("%d,%d: o changed", i, j)
			}
			for _, k := range want.Keys() {
				if got.Val(k) != want.Val(k) {
					t.Errorf("%d,%d: %s", i, j, k)
				}
			}
			got.Set("after", true) // the copy is its own
			if o.Has("after") {
				t.Errorf("%d,%d: shares keys with o", i, j)
			}
		}
	}
}
