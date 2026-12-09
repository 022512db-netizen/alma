package chromerelay

// G198: the extension's cdp_event frames, for Go's own listeners (the
// Remote Browser's screencast and page events, chromelive). Node's
// onCDPEvent/offCDPEvent: a Set of listeners per method, each called with
// the event's params and its tab, an error in one not reaching the others.

// CDPListener gets a cdp_event's params (undefined when it has none) and
// the tab it came from (hasTab false: no numeric tabId). It runs on the
// extension's read loop, so it must not wait for a request of its own.
type CDPListener = func(params any, tab float64, hasTab bool)

type cdpSub struct {
	id int
	fn CDPListener
}

// OnCDPEvent adds a listener for method until off is called.
func (h *Hub) OnCDPEvent(method string, fn CDPListener) (off func()) {
	h.evMu.Lock()
	defer h.evMu.Unlock()
	if h.ev == nil {
		h.ev = map[string][]cdpSub{}
	}
	h.evNext++
	id := h.evNext
	h.ev[method] = append(h.ev[method], cdpSub{id, fn})
	return func() {
		h.evMu.Lock()
		defer h.evMu.Unlock()
		subs := h.ev[method]
		for i, s := range subs {
			if s.id == id {
				subs = append(subs[:i:i], subs[i+1:]...)
				break
			}
		}
		if len(subs) == 0 {
			delete(h.ev, method)
		} else {
			h.ev[method] = subs
		}
	}
}

// emit calls method's listeners (no lock held).
func (h *Hub) emit(method string, params any, tab float64, hasTab bool) {
	h.evMu.Lock()
	subs := append([]cdpSub(nil), h.ev[method]...)
	h.evMu.Unlock()
	for _, s := range subs {
		func() {
			defer func() { _ = recover() }() // a listener's error is ignored
			s.fn(params, tab, hasTab)
		}()
	}
}

// OnClosePhones adds what else closes when a paired phone is removed
// (ClosePhones): the Remote Browser's phone sockets.
func (h *Hub) OnClosePhones(fn func(code int, reason string)) {
	h.evMu.Lock()
	h.phoneClosers = append(h.phoneClosers, fn)
	h.evMu.Unlock()
}
