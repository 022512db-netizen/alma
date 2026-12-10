package iabhost

import (
	"context"
	"errors"
	"math"
	"strconv"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G201d2a: the display at a phone's shape, made by the native app's bridge
// (desktop-native app/sl_vdisplay.go; iab-rtc-bridge.ts virtualDisplay).
//
//	main -> bridge : {t:'vdisplay', id: key, width, height}  makes, reshapes or (0×0) takes it away
//	bridge -> main : {t:'vdisplay', id, displayId, x, y, width, height, scale} | {t:'vdisplay', id, error}
//	main -> bridge : {t:'vdwindow', id: key, window}         moves a window onto key's display
//	bridge -> main : {t:'vdwindow', id, window, moved}

// VirtualDisplayInfo is where the bridge put the display.
type VirtualDisplayInfo struct {
	ID                         int64
	X, Y, Width, Height, Scale float64
}

var errNoVirtualDisplays = errors.New("unsupported: this Mac can't make a virtual display")

// How long a request waits for the bridge (vars: tests shorten them).
var (
	vdTimeout       = 25 * time.Second
	vdWindowTimeout = 1500 * time.Millisecond
)

// VirtualDisplays is virtualDisplays: the bridge can make the display.
func (h *Hub) VirtualDisplays() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.virtualDisplaysLocked()
}

func (h *Hub) virtualDisplaysLocked() bool {
	return h.rtc.host != nil && h.rtc.host.open() && h.rtc.virtualDisplay
}

// OnVirtualDisplays hears gone (the host's socket closed and its displays
// went with it) and back (a host that makes them is ready again); the
// answer unsubscribes.
func (h *Hub) OnVirtualDisplays(gone, back func()) func() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.rtc.vdListeners == nil {
		h.rtc.vdListeners = map[int]vdListener{}
	}
	h.rtc.vdNext++
	id := h.rtc.vdNext
	h.rtc.vdListeners[id] = vdListener{gone: gone, back: back}
	return func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.rtc.vdListeners, id)
	}
}

// vdListenersLocked: the listeners in the order they came.
func (h *Hub) vdListenersLocked() []vdListener {
	out := make([]vdListener, 0, len(h.rtc.vdListeners))
	for id := 1; id <= h.rtc.vdNext; id++ {
		if l, ok := h.rtc.vdListeners[id]; ok {
			out = append(out, l)
		}
	}
	return out
}

// WhenAvailable is whenAvailable(ms): true as soon as the bridge is up, or
// whether it is after d.
func (h *Hub) WhenAvailable(ctx context.Context, d time.Duration) bool {
	h.mu.Lock()
	if h.rtc.host != nil && h.rtc.host.open() {
		h.mu.Unlock()
		return true
	}
	ch := make(chan struct{})
	h.rtc.availWaiters = append(h.rtc.availWaiters, ch)
	h.mu.Unlock()
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ch:
	case <-t.C:
	case <-ctx.Done():
	}
	h.mu.Lock()
	for i, w := range h.rtc.availWaiters {
		if w == ch {
			h.rtc.availWaiters = append(h.rtc.availWaiters[:i], h.rtc.availWaiters[i+1:]...)
			break
		}
	}
	h.mu.Unlock()
	return h.RTCAvailable()
}

// VirtualDisplay makes (or reshapes) key's display for a phone of
// width×height points; 0×0 takes it away (nil, nil).
func (h *Hub) VirtualDisplay(ctx context.Context, key string, width, height float64) (*VirtualDisplayInfo, error) {
	h.mu.Lock()
	if !h.virtualDisplaysLocked() {
		h.mu.Unlock()
		return nil, errNoVirtualDisplays
	}
	host := h.rtc.host
	h.rtc.vdSeq++
	w := &vdWaiter{ch: make(chan vdReply, 1), seq: h.rtc.vdSeq}
	if h.rtc.vdWaiters == nil {
		h.rtc.vdWaiters = map[string][]*vdWaiter{}
	}
	h.rtc.vdWaiters[key] = append(h.rtc.vdWaiters[key], w)
	m := jsonx.NewObject()
	m.Set("t", "vdisplay")
	m.Set("id", key)
	m.Set("width", jsRound(width))
	m.Set("height", jsRound(height))
	m.Set("seq", w.seq)
	h.mu.Unlock()
	postBridge(host, m)

	t := time.NewTimer(vdTimeout)
	defer t.Stop()
	var r vdReply
	select {
	case r = <-w.ch:
	case <-t.C:
		r = vdReply{err: errors.New("the virtual display did not come up in time")}
	case <-ctx.Done():
		r = vdReply{err: ctx.Err()}
	}
	h.mu.Lock()
	h.dropVDWaiterLocked(key, w)
	h.mu.Unlock()
	return r.info, r.err
}

func (h *Hub) dropVDWaiterLocked(key string, w *vdWaiter) {
	list := h.rtc.vdWaiters[key]
	for i, x := range list {
		if x == w {
			list = append(list[:i:i], list[i+1:]...)
			break
		}
	}
	if len(list) == 0 {
		delete(h.rtc.vdWaiters, key)
	} else {
		h.rtc.vdWaiters[key] = list
	}
}

// MoveWindowOnto moves window wid onto key's display; an older bridge that
// never answers counts as moved (the caller still raises it).
func (h *Hub) MoveWindowOnto(ctx context.Context, key string, wid int64) bool {
	h.mu.Lock()
	if !h.virtualDisplaysLocked() {
		h.mu.Unlock()
		return false
	}
	host := h.rtc.host
	wk := key + ":" + strconv.FormatInt(wid, 10)
	ch := make(chan bool, 1)
	if h.rtc.vdWinWaiters == nil {
		h.rtc.vdWinWaiters = map[string][]chan bool{}
	}
	h.rtc.vdWinWaiters[wk] = append(h.rtc.vdWinWaiters[wk], ch)
	m := jsonx.NewObject()
	m.Set("t", "vdwindow")
	m.Set("id", key)
	m.Set("window", wid)
	h.mu.Unlock()
	postBridge(host, m)

	t := time.NewTimer(vdWindowTimeout)
	defer t.Stop()
	moved := true
	select {
	case moved = <-ch:
	case <-t.C:
	case <-ctx.Done():
		moved = false
	}
	h.mu.Lock()
	list := h.rtc.vdWinWaiters[wk]
	for i, x := range list {
		if x == ch {
			list = append(list[:i:i], list[i+1:]...)
			break
		}
	}
	if len(list) == 0 {
		delete(h.rtc.vdWinWaiters, wk)
	} else {
		h.rtc.vdWinWaiters[wk] = list
	}
	h.mu.Unlock()
	return moved
}

// answerVirtualDisplaysLocked answers key's first waiter (the bridge
// answers one key's requests in order), or every waiter when key is "".
// The answered waiters leave the list. False: none was waiting.
func (h *Hub) answerVirtualDisplaysLocked(key string, r vdReply) bool {
	hit := false
	for k, list := range h.rtc.vdWaiters {
		if key != "" && k != key {
			continue
		}
		n := len(list)
		if key != "" && n > 1 {
			n = 1
		}
		for _, w := range list[:n] {
			w.ch <- r
			hit = true
		}
		if rest := list[n:]; len(rest) > 0 {
			h.rtc.vdWaiters[k] = append([]*vdWaiter(nil), rest...)
		} else {
			delete(h.rtc.vdWaiters, k)
		}
	}
	return hit
}

func (h *Hub) answerVDWindowsLocked(wk string, moved bool) bool {
	hit := false
	for k, list := range h.rtc.vdWinWaiters {
		if wk != "" && k != wk {
			continue
		}
		n := len(list)
		if wk != "" && n > 1 {
			n = 1
		}
		for _, ch := range list[:n] {
			ch <- moved
			hit = true
		}
		if rest := list[n:]; len(rest) > 0 {
			h.rtc.vdWinWaiters[k] = append([]chan bool(nil), rest...)
		} else {
			delete(h.rtc.vdWinWaiters, k)
		}
	}
	return hit
}

// vdAnswer reads a vdisplay or vdwindow frame; false when no Go request
// waits for it (Node's own, passed up).
func (h *Hub) vdAnswer(c *client, m *jsonx.Object) bool {
	key, ok := m.Val("id").(string)
	if !ok {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.rtc.host != c {
		return false
	}
	if m.Val("t") == "vdwindow" {
		wid, ok := m.Val("window").(float64)
		if !ok {
			return false
		}
		return h.answerVDWindowsLocked(key+":"+strconv.FormatInt(int64(wid), 10), m.Val("moved") == true)
	}
	// The bridge echoes the request's seq: its answer goes to that request
	// alone, and one that came after its asker gave up goes to none (taken
	// in order, it was the next request's answer, a display at a shape
	// asked for before: 2026-12-11).
	seq := int64(-1)
	if v, ok := m.Val("seq").(float64); ok {
		seq = int64(v)
	}
	answer := func(r vdReply) bool {
		if seq < 0 {
			return h.answerVirtualDisplaysLocked(key, r)
		}
		// Only this server numbers its requests (Node's never do): a late
		// answer is ours, dropped here rather than handed on.
		h.answerVDSeqLocked(key, seq, r)
		return true
	}
	if e, ok := m.Val("error").(string); ok {
		return answer(vdReply{err: errors.New(e)})
	}
	num := func(k string) float64 {
		v, ok := m.Val(k).(float64)
		if !ok || math.IsNaN(v) || math.IsInf(v, 0) {
			return 0
		}
		return v
	}
	var info *VirtualDisplayInfo
	if id := num("displayId"); id > 0 {
		info = &VirtualDisplayInfo{ID: int64(id), X: num("x"), Y: num("y"), Width: num("width"), Height: num("height"), Scale: num("scale")}
		if info.Scale == 0 {
			info.Scale = 2
		}
	}
	return answer(vdReply{info: info})
}

// answerVDSeqLocked answers key's waiter numbered seq, if it still waits.
func (h *Hub) answerVDSeqLocked(key string, seq int64, r vdReply) bool {
	list := h.rtc.vdWaiters[key]
	for i, w := range list {
		if w.seq != seq {
			continue
		}
		w.ch <- r
		list = append(list[:i:i], list[i+1:]...)
		if len(list) == 0 {
			delete(h.rtc.vdWaiters, key)
		} else {
			h.rtc.vdWaiters[key] = list
		}
		return true
	}
	return false
}

// jsRound is Math.round.
func jsRound(x float64) float64 { return math.Floor(x + 0.5) }
