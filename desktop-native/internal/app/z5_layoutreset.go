package app

import "sync"

// layoutReset.ts's LAYOUT_RESET_EVENT is a window CustomEvent: a reset
// reaches the subscribers of the renderer that requested it and no other.
// The subscriber list is therefore kept per App (one App is one main
// window), never in a process-wide list that would let one window's reset
// move another window's dock, or keep a closed window's handlers alive.

var (
	z5LayoutMu   sync.Mutex
	z5LayoutSubs = map[*App][]func(sidebar, artifactPanel float32){}
)

// z5OnLayoutReset is onLayoutReset for this window. It returns the
// unsubscribe.
func (a *App) z5OnLayoutReset(fn func(sidebar, artifactPanel float32)) func() {
	z5LayoutMu.Lock()
	defer z5LayoutMu.Unlock()
	z5LayoutSubs[a] = append(z5LayoutSubs[a], fn)
	i := len(z5LayoutSubs[a]) - 1
	return func() {
		z5LayoutMu.Lock()
		defer z5LayoutMu.Unlock()
		if s := z5LayoutSubs[a]; i < len(s) {
			s[i] = nil
		}
	}
}

// z5LayoutResetFire dispatches the reset to this window's subscribers.
func (a *App) z5LayoutResetFire(sidebar, artifactPanel float32) {
	z5LayoutMu.Lock()
	subs := append([]func(float32, float32){}, z5LayoutSubs[a]...)
	z5LayoutMu.Unlock()
	for _, fn := range subs {
		if fn != nil {
			fn(sidebar, artifactPanel)
		}
	}
}

// z5LayoutResetDrop forgets a closed window's subscribers.
func (a *App) z5LayoutResetDrop() {
	z5LayoutMu.Lock()
	delete(z5LayoutSubs, a)
	z5LayoutMu.Unlock()
}
