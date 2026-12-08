package app

// The privacy screen (X: @JasonLeeForOnly, @5u9ar2): while a phone shows
// and drives this computer (/ws/screen), every monitor of the computer
// itself can be covered by a plain black curtain, so people near it see
// nothing of what is done from the phone. The phone still sees the real
// desktop: the curtain is kept out of the very captures that make its
// picture, and it takes no input, so the phone's clicks and keys reach the
// windows under it.
//
// The server (electron/screen-privacy.ts) asks for it through the capture
// host while any phone that wants it is connected, again every couple of
// seconds:
//
//	POST /screen/privacy {on, ttlMs?} -> {state: on|off|dismissed|unsupported, error?, windows?}
//
// The curtain only lasts ttlMs past the last ask, so a server that dies or
// hangs takes it down with it; an app that quits or crashes takes its
// windows with it. Someone at the computer lifts it by holding Esc (keys
// from the phone don't count); it stays lifted until the phone turns it off
// and on again. A curtain the capture would see is never left up: the
// platform proves it is out of the picture before answering (state
// unsupported otherwise), as a black picture on the phone is worse than no
// curtain.

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// slpCurtain is one curtain up on the platform's monitors.
type slpCurtain interface {
	// Close takes it down.
	Close()
	// Windows are its native window ids (HWNDs, macOS window numbers),
	// for captures that leave windows out by id.
	Windows() []uint64
}

// errSlpLater: no curtain right now (the computer is locked), asked again
// on the next heartbeat; any other error from show is for the session.
var errSlpLater = errors.New("the privacy screen goes up once the computer is unlocked")

// slpText is what the curtain says, dim and centred.
type slpText struct {
	Line, Hint string
}

// slpShowFunc puts a curtain up; dismissed runs (once, on any goroutine)
// when someone at the computer lifts it.
type slpShowFunc func(t slpText, dismissed func()) (slpCurtain, error)

const (
	slpDefaultTTL = 8 * time.Second
	slpMinTTL     = 2 * time.Second
	slpMaxTTL     = time.Minute
)

// slpMgr holds the curtain and why it is (or isn't) up.
type slpMgr struct {
	show  slpShowFunc
	text  func() slpText
	after func(d time.Duration, f func()) func() bool // a timer; answers its Stop

	mu  sync.Mutex
	cur slpCurtain
	// gen counts asks to put it up after an off; a dismiss or expiry of an
	// older curtain is ignored.
	gen       int
	dismissed bool
	// unsupported: why this computer can't keep the curtain out of the
	// picture; kept until the server turns it off (one try per session, so
	// the monitors never flash black on every ask).
	unsupported string
	// showing: a curtain is on its way up (outside the lock).
	showing   bool
	stopTimer func() bool
	timerSeq  int
}

func newSlpMgr(show slpShowFunc) *slpMgr {
	return &slpMgr{
		show: show,
		text: func() slpText {
			return slpText{
				Line: i18n.T("phone.privacyCurtain", "In use remotely with Alma"),
				Hint: i18n.T("phone.privacyCurtainHint", "Hold Esc to show the screen"),
			}
		},
		after: func(d time.Duration, f func()) func() bool { return time.AfterFunc(d, f).Stop },
	}
}

// slpReply is the route's answer.
type slpReply struct {
	State   string   `json:"state"`
	Error   string   `json:"error,omitempty"`
	Windows []uint64 `json:"windows,omitempty"`
}

// set answers one ask: on with how long it lasts unless asked again, or off.
func (m *slpMgr) set(on bool, ttl time.Duration) slpReply {
	if ttl <= 0 {
		ttl = slpDefaultTTL
	}
	ttl = min(max(ttl, slpMinTTL), slpMaxTTL)
	m.mu.Lock()
	if !on {
		cur := m.reset()
		m.mu.Unlock()
		if cur != nil {
			cur.Close()
		}
		return slpReply{State: "off"}
	}
	m.arm(ttl)
	switch {
	case m.unsupported != "":
		r := slpReply{State: "unsupported", Error: m.unsupported}
		m.mu.Unlock()
		return r
	case m.dismissed:
		m.mu.Unlock()
		return slpReply{State: "dismissed"}
	case m.cur != nil:
		r := slpReply{State: "on", Windows: m.cur.Windows()}
		m.mu.Unlock()
		return r
	case m.showing:
		m.mu.Unlock()
		return slpReply{State: "on"}
	}
	if m.show == nil {
		m.unsupported = "This computer can't show a privacy screen"
		r := slpReply{State: "unsupported", Error: m.unsupported}
		m.mu.Unlock()
		return r
	}
	m.gen++
	gen := m.gen
	m.showing = true
	m.mu.Unlock()
	// Showing takes a moment (the fade, the proof it is out of the
	// picture): not under the lock, so an off can still come in.
	c, err := m.show(m.text(), func() { m.dismiss(gen) })
	m.mu.Lock()
	defer m.mu.Unlock()
	if gen == m.gen {
		m.showing = false
	}
	if errors.Is(err, errSlpLater) {
		return slpReply{State: "off", Error: err.Error()}
	}
	if err != nil {
		if gen == m.gen {
			m.unsupported = err.Error()
		}
		log.Printf("[screen-live] privacy screen: %v", err)
		return slpReply{State: "unsupported", Error: err.Error()}
	}
	if gen != m.gen || m.dismissed || m.stopTimer == nil {
		// Turned off (or expired, or lifted) while it came up.
		go c.Close()
		if m.dismissed {
			return slpReply{State: "dismissed"}
		}
		return slpReply{State: "off"}
	}
	m.cur = c
	log.Printf("[screen-live] privacy screen up (%d windows)", len(c.Windows()))
	return slpReply{State: "on", Windows: c.Windows()}
}

// arm (re)starts the expiry; m.mu held.
func (m *slpMgr) arm(ttl time.Duration) {
	if m.stopTimer != nil {
		m.stopTimer()
	}
	m.timerSeq++
	seq := m.timerSeq
	m.stopTimer = m.after(ttl, func() {
		m.mu.Lock()
		if seq != m.timerSeq || m.stopTimer == nil {
			// Asked again or turned off since.
			m.mu.Unlock()
			return
		}
		m.stopTimer = nil
		cur := m.reset()
		m.mu.Unlock()
		if cur != nil {
			log.Printf("[screen-live] privacy screen: the server stopped asking, taken down")
			cur.Close()
		}
	})
}

// reset forgets everything and answers the curtain to close; m.mu held.
func (m *slpMgr) reset() slpCurtain {
	if m.stopTimer != nil {
		m.stopTimer()
		m.stopTimer = nil
	}
	cur := m.cur
	m.cur = nil
	m.dismissed = false
	m.unsupported = ""
	m.showing = false
	m.gen++
	return cur
}

// dismiss: someone at the computer lifted curtain gen.
func (m *slpMgr) dismiss(gen int) {
	m.mu.Lock()
	if gen != m.gen {
		m.mu.Unlock()
		return
	}
	cur := m.cur
	m.cur = nil
	m.dismissed = true
	m.mu.Unlock()
	log.Printf("[screen-live] privacy screen lifted at the computer")
	if cur != nil {
		cur.Close()
	}
}

// close takes it down for good (the app is quitting).
func (m *slpMgr) close() {
	m.mu.Lock()
	cur := m.reset()
	m.mu.Unlock()
	if cur != nil {
		cur.Close()
	}
}

var slpOnce sync.Once
var slpShared *slpMgr

// slpManager is the app's one curtain (slpShow is the platform's, nil
// where there is none).
func slpManager() *slpMgr {
	slpOnce.Do(func() { slpShared = newSlpMgr(slpShow) })
	return slpShared
}

// slpRoutes adds POST /screen/privacy to the capture host.
func slpRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /screen/privacy", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			On    bool    `json:"on"`
			TTLMs float64 `json:"ttlMs"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
			http.Error(w, `{"error":"bad request"}`, http.StatusBadRequest)
			return
		}
		reply := slpManager().set(req.On, time.Duration(req.TTLMs)*time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(reply)
	})
}
