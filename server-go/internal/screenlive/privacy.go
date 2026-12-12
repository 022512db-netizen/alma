package screenlive

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// The privacy screen (screen-privacy.ts): while a phone that wants it shows
// and drives this computer, the native app covers the computer's own
// monitors with a black curtain the phone's picture leaves out
// (desktop-native sl_privacy.go). The phone asks with
// {type:'privacy_screen', on} and hears the privacyScreen field of its
// status: off | on | dismissed (lifted at the computer holding Esc) |
// unsupported. The app keeps the curtain only ttl past the last ask, so it
// is asked again every few seconds: a server that dies takes it down.

const (
	PrivacyHeartbeat = 2 * time.Second
	PrivacyTTL       = 8 * time.Second
	// PrivacyDropHold: how long the curtain outlasts a socket that dropped
	// without saying it left, for the phone to come back and ask again.
	PrivacyDropHold = 5 * time.Second
)

type PrivacyReply struct {
	State   string
	Error   string
	Windows []float64
}

// PrivacyPost is POST /screen/privacy on the native app.
type PrivacyPost func(ctx context.Context, on bool, ttl time.Duration) (PrivacyReply, error)

// ParsePrivacyReply reads the app's answer; anything else is unsupported.
func ParsePrivacyReply(body any) PrivacyReply {
	b, _ := jsonx.AsObject(body)
	r := PrivacyReply{State: "unsupported"}
	if b == nil {
		return r
	}
	switch st, _ := b.Val("state").(string); st {
	case "off", "on", "dismissed", "unsupported":
		r.State = st
	}
	if e, ok := b.Val("error").(string); ok {
		r.Error = e
	}
	if list, ok := b.Val("windows").([]any); ok {
		r.Windows = []float64{}
		for _, w := range list {
			if f, ok := w.(float64); ok {
				r.Windows = append(r.Windows, f)
			}
		}
	}
	return r
}

type privacyAsk struct{ on, reraise bool }

type PrivacyScreen struct {
	post      PrivacyPost
	heartbeat time.Duration
	ttl       time.Duration
	afterFunc func(time.Duration, func()) func() bool
	logf      func(string, ...any)

	mu        sync.Mutex
	idle      *sync.Cond
	wanted    map[any]bool
	listeners map[int]func()
	nextL     int
	reply     PrivacyReply
	timer     *timer
	inflight  bool
	// next: the ask queued behind the one in flight; the newest wins.
	next *privacyAsk
}

// NewPrivacyScreen: zero heartbeat and ttl are the defaults.
func NewPrivacyScreen(post PrivacyPost, heartbeat, ttl time.Duration, afterFunc func(time.Duration, func()) func() bool, logf func(string, ...any)) *PrivacyScreen {
	if heartbeat <= 0 {
		heartbeat = PrivacyHeartbeat
	}
	if ttl <= 0 {
		ttl = PrivacyTTL
	}
	if afterFunc == nil {
		afterFunc = func(d time.Duration, f func()) func() bool { return time.AfterFunc(d, f).Stop }
	}
	if logf == nil {
		logf = func(string, ...any) {}
	}
	p := &PrivacyScreen{post: post, heartbeat: heartbeat, ttl: ttl, afterFunc: afterFunc, logf: logf,
		wanted: map[any]bool{}, listeners: map[int]func(){}, reply: PrivacyReply{State: "off"}}
	p.idle = sync.NewCond(&p.mu)
	return p
}

// StateFor is what one socket's status says.
func (p *PrivacyScreen) StateFor(owner any) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.wanted[owner] {
		if p.reply.State == "off" {
			return "on"
		}
		return p.reply.State
	}
	if p.reply.State == "unsupported" && len(p.wanted) > 0 {
		return "unsupported"
	}
	return "off"
}

// Windows: the curtain's windows (for captures that leave windows out by id).
func (p *PrivacyScreen) Windows() []float64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.reply.State != "on" || p.reply.Windows == nil {
		return []float64{}
	}
	return append([]float64(nil), p.reply.Windows...)
}

func (p *PrivacyScreen) Active() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.wanted) > 0
}

// Subscribe hears every change of state (to send the phones a status); it
// runs with no lock of the privacy screen held.
func (p *PrivacyScreen) Subscribe(listener func()) func() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.nextL++
	id := p.nextL
	p.listeners[id] = listener
	return func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		delete(p.listeners, id)
	}
}

// Set: a phone turns it on or off.
func (p *PrivacyScreen) Set(owner any, on bool) {
	if !on {
		p.Release(owner)
		return
	}
	p.mu.Lock()
	fresh := !p.wanted[owner]
	p.wanted[owner] = true
	// Lifted at the computer: asked for again, it comes back up (the app
	// keeps it lifted until it is turned off and on).
	reraise := p.reply.State == "dismissed"
	if fresh || reraise {
		p.askLocked(true, reraise)
	}
	p.ensureTimerLocked()
	p.mu.Unlock()
	if fresh {
		p.emit()
	}
}

// Release: a phone turned it off or left.
func (p *PrivacyScreen) Release(owner any) {
	p.mu.Lock()
	if !p.wanted[owner] {
		p.mu.Unlock()
		return
	}
	delete(p.wanted, owner)
	if len(p.wanted) == 0 {
		p.stopTimerLocked()
		p.askLocked(false, false)
		p.mu.Unlock()
		return
	}
	p.mu.Unlock()
	p.emit()
}

// ReleaseLater: a phone's socket dropped without saying it left. Picking
// another monitor or window on the phone opens a new socket, and the curtain
// came down for the seconds until that one asked for it again, the
// computer's screen in plain view (Discord: Axel Burks); it stays up hold
// for that ask instead.
func (p *PrivacyScreen) ReleaseLater(owner any, hold time.Duration) {
	p.mu.Lock()
	wanted := p.wanted[owner]
	p.mu.Unlock()
	if !wanted {
		return
	}
	p.afterFunc(hold, func() { p.Release(owner) })
}

// ReleaseAll: every phone gone (shutdown).
func (p *PrivacyScreen) ReleaseAll() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.wanted) == 0 {
		return
	}
	p.wanted = map[any]bool{}
	p.stopTimerLocked()
	p.askLocked(false, false)
}

// Settled waits for the asks in flight (tests).
func (p *PrivacyScreen) Settled() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for p.inflight {
		p.idle.Wait()
	}
}

func (p *PrivacyScreen) ensureTimerLocked() {
	if p.timer != nil {
		return
	}
	p.timer = startEvery(p.afterFunc, p.heartbeat, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if len(p.wanted) > 0 && !p.inflight {
			p.askLocked(true, false)
		}
	})
}

func (p *PrivacyScreen) stopTimerLocked() {
	p.timer.cancel()
	p.timer = nil
}

func (p *PrivacyScreen) askLocked(on, reraise bool) {
	if p.inflight {
		// An off then an on behind it must still lift the old curtain:
		// keep the re-raise of a queued on.
		r := reraise
		if p.next != nil {
			r = r || p.next.reraise || (on && !p.next.on)
		}
		p.next = &privacyAsk{on: on, reraise: r}
		return
	}
	p.inflight = true
	go p.run(on, reraise)
}

func (p *PrivacyScreen) run(on, reraise bool) {
	var reply PrivacyReply
	var err error
	if reraise {
		_, err = p.post(context.Background(), false, p.ttl)
	}
	if err == nil {
		reply, err = p.post(context.Background(), on, p.ttl)
	}
	if err != nil {
		if on {
			reply = PrivacyReply{State: "unsupported", Error: errMessage(err)}
		} else {
			reply = PrivacyReply{State: "off"}
		}
	}
	p.mu.Lock()
	changed := false
	// An answer to an ask nobody wants any more is dropped.
	if !on || len(p.wanted) > 0 {
		before := p.reply
		p.reply = reply
		if before.State != reply.State {
			changed = true
			if reply.State == "unsupported" {
				p.logf("[screen-live] privacy screen unsupported: %s", reply.Error)
			} else {
				p.logf("[screen-live] privacy screen %s", reply.State)
			}
		}
	}
	p.inflight = false
	n := p.next
	p.next = nil
	if n != nil && n.on == (len(p.wanted) > 0) {
		p.askLocked(n.on, n.reraise)
	}
	if !p.inflight {
		p.idle.Broadcast()
	}
	p.mu.Unlock()
	if changed {
		p.emit()
	}
}

func (p *PrivacyScreen) emit() {
	p.mu.Lock()
	ids := make([]int, 0, len(p.listeners))
	for id := range p.listeners {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	list := make([]func(), 0, len(ids))
	for _, id := range ids {
		list = append(list, p.listeners[id])
	}
	p.mu.Unlock()
	for _, l := range list {
		l()
	}
}
