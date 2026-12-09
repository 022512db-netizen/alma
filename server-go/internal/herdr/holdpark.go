package herdr

// hold-park.ts: the size a terminal view holds a herdr-core pane at, kept
// after the view closes (ParkedHolds), and what one screen socket asks for
// (ViewHold).

import "sync"

// ScreenHold is HerdrCoreHold as a view uses it: *CoreHold is one.
type ScreenHold interface {
	Resize(cols, rows int)
	Close()
	Ended() bool
	Size() (cols, rows int)
}

// ParkedHolds is the holds of terminal views that closed, kept by pane.
// herdr-core sizes a terminal no viewer holds to its headless 200×120, so
// a desktop view that closed sent its pane back to 200 columns, and on the
// phone each wrapped row ran on into the next. A parked hold keeps the pane
// at the size it was last shown at until a view takes it again or the
// terminal ends.
type ParkedHolds struct {
	limit int
	mu    sync.Mutex
	held  map[string]ScreenHold
	order []string // held's keys, oldest first (a Map's order)
}

// NewParkedHolds keeps at most limit holds (0: 32).
func NewParkedHolds(limit int) *ParkedHolds {
	if limit <= 0 {
		limit = 32
	}
	return &ParkedHolds{limit: limit, held: map[string]ScreenHold{}}
}

func (p *ParkedHolds) drop(pane string) {
	delete(p.held, pane)
	for i, k := range p.order {
		if k == pane {
			p.order = append(p.order[:i:i], p.order[i+1:]...)
			return
		}
	}
}

// Take is the pane's parked hold, for a view opening on it; nil when none
// is still held.
func (p *ParkedHolds) Take(pane string) ScreenHold {
	p.mu.Lock()
	defer p.mu.Unlock()
	h := p.held[pane]
	p.drop(pane)
	if h == nil || h.Ended() {
		return nil
	}
	return h
}

// Park keeps a closed view's hold; the pane's older one, and the oldest
// past the limit, let go.
func (p *ParkedHolds) Park(pane string, hold ScreenHold) {
	p.mu.Lock()
	old := p.held[pane]
	p.drop(pane)
	var closing []ScreenHold
	if old != nil && old != hold {
		closing = append(closing, old)
	}
	if !hold.Ended() {
		p.held[pane] = hold
		p.order = append(p.order, pane)
		for _, k := range append([]string(nil), p.order...) {
			if p.held[k].Ended() {
				p.drop(k)
			}
		}
		for len(p.held) > p.limit {
			k := p.order[0]
			closing = append(closing, p.held[k])
			p.drop(k)
		}
	}
	p.mu.Unlock()
	for _, h := range closing {
		h.Close()
	}
}

// Size is how many holds are parked.
func (p *ParkedHolds) Size() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.held)
}

// TakenHold is a hold a view took: the parked one it took over and the
// size that one had (Before, when HasBefore), or a new one.
type TakenHold struct {
	Hold       ScreenHold
	HasBefore  bool
	BeforeCols int
	BeforeRows int
}

// ViewHold is the size one screen socket asks for. A desktop's terminal
// view holds the pane at its grid, and the hold is parked when the view
// closes. A phone asks only while its keyboard is up (typing), for the
// rows above the keyboard; when the keyboard goes, or the phone leaves,
// the pane gets its size back: the parked hold it took over goes back to
// its size and is parked again, and a hold of its own lets go.
type ViewHold struct {
	take func(cols, rows int) *TakenHold
	park func(ScreenHold)

	mu     sync.Mutex
	hold   ScreenHold
	before *TakenHold // nil: none
	typing bool
}

// NewViewHold is new ViewHold(take, park).
func NewViewHold(take func(cols, rows int) *TakenHold, park func(ScreenHold)) *ViewHold {
	return &ViewHold{take: take, park: park}
}

// Ask holds the pane at cols×rows; false when it can't be held (an old
// herdr's pane).
func (v *ViewHold) Ask(cols, rows int, typing bool) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.hold != nil && !v.hold.Ended() {
		v.hold.Resize(cols, rows)
	} else {
		v.hold, v.before = nil, nil
		if taken := v.take(cols, rows); taken != nil {
			v.hold = taken.Hold
			if taken.HasBefore {
				v.before = taken
			}
		}
	}
	v.typing = typing
	return v.hold != nil
}

// Release: the view let go (the keyboard went away, or the socket closed).
func (v *ViewHold) Release() {
	v.mu.Lock()
	defer v.mu.Unlock()
	hold := v.hold
	v.hold = nil
	if hold == nil {
		return
	}
	switch {
	case !v.typing:
		v.park(hold)
	case v.before != nil && !hold.Ended():
		hold.Resize(v.before.BeforeCols, v.before.BeforeRows)
		v.park(hold)
	default:
		hold.Close()
	}
	v.before = nil
	v.typing = false
}
