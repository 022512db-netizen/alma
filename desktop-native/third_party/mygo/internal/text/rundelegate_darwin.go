//go:build darwin

package text

import (
	"runtime"
	"unsafe"

	"github.com/ebitengine/purego"
)

// The leaves of rundelegate_darwin_*.s.
func runDelegateDealloc()
func runDelegateAscent()
func runDelegateDescent()
func runDelegateWidth()
func runDelegateFuncs() (dealloc, ascent, descent, width uintptr)

// runDelegateCallbacks is a CTRunDelegateCallbacks, version 1.
type runDelegateCallbacks struct {
	version                         int
	dealloc, ascent, descent, width uintptr
}

// delegates makes Core Text's run delegates, which give inline objects
// their size from metrics a delegate's refCon points at.
type delegates struct {
	create    uintptr // CTRunDelegateCreate
	attribute uintptr // kCTRunDelegateAttributeName
	callbacks runDelegateCallbacks
}

var runDelegates delegates

// initDelegates finds Core Text's run delegates in the framework text.
func initDelegates(text uintptr, optional func(lib uintptr, name string) uintptr) {
	d := &runDelegates
	if sym, err := purego.Dlsym(text, "CTRunDelegateCreate"); err == nil {
		d.create = sym
	}
	d.attribute = optional(text, "kCTRunDelegateAttributeName")
	dealloc, ascent, descent, width := runDelegateFuncs()
	d.callbacks = runDelegateCallbacks{version: 1, dealloc: dealloc, ascent: ascent, descent: descent, width: width}
}

// delegateMetrics are the metrics the run delegates of one text read,
// pinned. Core Text reads them whenever it lays out that text's runs, as
// when a kept typesetter breaks its text at a new width
// (coretext_ts_darwin.go), so they live as long as its typesetter: freed
// with the next text instead, a kept paragraph re-broken after the memory
// was reused read whatever it held as its objects' widths, and every inline
// code's padding stood on a line of its own (X: @Tomyu_2034).
type delegateMetrics struct {
	metrics [][3]float64
	pinner  runtime.Pinner
}

// newMetrics makes room for the metrics of n objects; nil when n is 0.
func (d *delegates) newMetrics(n int) *delegateMetrics {
	if n <= 0 || d.create == 0 || d.attribute == 0 {
		return nil
	}
	m := &delegateMetrics{metrics: make([][3]float64, n)}
	m.pinner.Pin(&m.metrics[0])
	m.pinner.Pin(&d.callbacks)
	return m
}

// delegate returns a run delegate, owned, giving object k of m its height
// above the baseline, its descent below it and its width.
func (d *delegates) delegate(m *delegateMetrics, k int, width, height, descent float32) uintptr {
	if m == nil || k >= len(m.metrics) {
		return 0
	}
	m.metrics[k] = [3]float64{float64(height), float64(descent), float64(width)}
	r, _, _ := purego.SyscallN(d.create, uintptr(unsafe.Pointer(&d.callbacks)), uintptr(unsafe.Pointer(&m.metrics[k])))
	return r
}

// release lets go of m, once the typesetter made with its delegates is
// released.
func (m *delegateMetrics) release() {
	if m != nil {
		m.pinner.Unpin()
	}
}
