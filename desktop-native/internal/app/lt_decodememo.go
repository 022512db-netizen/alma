package app

import (
	"bytes"
	"sync"
	"unsafe"
)

// A long conversation crashed (X, 2026-11-17: "一个会话太多轮，软件有可能会
// 崩溃退出"). Every frame decoded each visible tool's whole output again,
// up to six times over (herdr cards, ACP diffs, approval decision, result,
// Bash output, images): a 10 MB grep output took seconds a frame, and the
// garbage drove the app's memory past 1.5 GB while scrolling. A part's
// output does not change once written, so what it decodes to is kept,
// keyed by its bytes: the same backing array, length, and ends.

// ltMemoMin is the size below which decoding again is cheaper than the
// lookup's bookkeeping.
const ltMemoMin = 4 << 10

type ltMemoKey struct {
	p          unsafe.Pointer
	n          int
	kind       string
	head, tail [16]byte
}

var ltMemo struct {
	mu sync.Mutex
	m  map[ltMemoKey]any
}

// ltDecodeOnce is fn's result for raw, computed once per kind while raw
// is in the cache. Callers must not change what it returns.
func ltDecodeOnce[T any](raw []byte, kind string, fn func() T) T {
	if len(raw) < ltMemoMin {
		return fn()
	}
	k := ltMemoKey{p: unsafe.Pointer(unsafe.SliceData(raw)), n: len(raw), kind: kind}
	copy(k.head[:], raw)
	copy(k.tail[:], raw[len(raw)-16:])
	ltMemo.mu.Lock()
	v, ok := ltMemo.m[k]
	ltMemo.mu.Unlock()
	if ok {
		return v.(T)
	}
	r := fn()
	ltMemo.mu.Lock()
	if ltMemo.m == nil || len(ltMemo.m) >= 256 {
		ltMemo.m = map[ltMemoKey]any{} // the key pins raw: keep few
	}
	ltMemo.m[k] = r
	ltMemo.mu.Unlock()
	return r
}

// ltHasHerdrLine is whether raw can hold a herdr chat line at all: the
// line's words survive JSON quoting as they are.
func ltHasHerdrLine(raw []byte) bool { return bytes.Contains(raw, []byte("Herdr chat ")) }
