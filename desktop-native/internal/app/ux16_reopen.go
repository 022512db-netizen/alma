package app

// ⌘⇧T in the browser panel reopens the tab closed last, as in a browser
// and after T3Code's view.reopenClosed: its page, title and environment,
// in front. The tabs a workspace closed are kept newest last, a few dozen
// at most, for the session.

const bpClosedMax = 25

type bpClosed struct {
	url, title, envID string
}

// remember keeps t, about to close, for ⌘⇧T; a blank tab has nothing to
// bring back.
func (w *bpWs) remember(t *bpTab) {
	if t.url == "" {
		return
	}
	w.closed = append(w.closed, bpClosed{url: t.url, title: t.title, envID: t.envID})
	if n := len(w.closed); n > bpClosedMax {
		w.closed = append(w.closed[:0], w.closed[n-bpClosedMax:]...)
	}
}

// forgetEnv drops the closed tabs of a deleted environment.
func (w *bpWs) forgetEnv(envID string) {
	kept := w.closed[:0]
	for _, x := range w.closed {
		if x.envID != envID {
			kept = append(kept, x)
		}
	}
	w.closed = kept
}

// bpReopen brings the newest closed tab back, in front. A blank tab left
// in front (the strip's fresh one after the last close) takes it.
func (a *App) bpReopen(w *bpWs) bool {
	n := len(w.closed)
	if n == 0 {
		return false
	}
	x := w.closed[n-1]
	w.closed = w.closed[:n-1]
	t := w.activeTab()
	if t == nil || t.url != "" || t.pinned || t.envID != x.envID {
		t = a.bpBlank(x.envID)
		w.tabs = append(w.tabs, t)
	}
	t.url, t.title, t.origin = x.url, x.title, "user"
	w.active = t.id
	a.update(func() {})
	return true
}
