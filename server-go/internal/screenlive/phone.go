package screenlive

import (
	"fmt"
	"time"

	"github.com/yetone/alma/server-go/internal/iabhost"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// The session's share of what the sockets have in common (screen-live.ts):
// the display at the phone's shape, windows fitted to it, the Mac's menu
// bar and Dock, and the privacy screen.

// The menu bar and Dock the phone hid go back a moment after the last
// phone leaves, so one stepping out to the home screen and straight back
// doesn't make the Mac's bars jump; at once (as soon as macOS takes it)
// when the phone left on purpose or went silent.
const (
	macChromeRestoreAfter = 20 * time.Second
	macChromeLeaveAfter   = 1500 * time.Millisecond
)

// beforePhoneDisplay: what showed before the phone's display.
type beforePhoneDisplay struct{ displayID, windowID *int64 }

// sessionPhone is the session as the phone display's holder.
type sessionPhone struct{ s *Session }

func (p sessionPhone) Lost(why string) error {
	s := p.s
	if why == "" {
		why = PhoneDisplayTaken
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.phoneReclaim.Lost(why)
	if s.leavePhoneLocked(why) {
		s.afterPhoneLeftLocked()
	}
	return nil
}

func (p sessionPhone) Regain() {
	s := p.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.phoneWant == nil || s.phoneShown != nil {
		return
	}
	w := *s.phoneWant
	s.d.Logf("[screen-live] phone display: the Mac's app is back, asking again for a %s×%s phone", jsonx.FormatNumber(w.W), jsonx.FormatNumber(w.H))
	s.setPhoneDisplayLocked(&w, nil)
}

func (s *Session) phoneKey() string { return fmt.Sprintf("screen-%d", s.id) }

func copyID(p *int64) *int64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// setPhoneDisplayLocked shows the phone's display for a picture of size
// points, or (nil) the Mac's own again; done runs (with mu held) after.
func (s *Session) setPhoneDisplayLocked(size *Size, done func()) {
	if size != nil {
		w := *size
		size = &w
		s.phoneWant = &w
	} else {
		s.phoneWant = nil
	}
	go func() {
		s.phoneOps.run(func() { s.phoneOp(size) })
		if done != nil {
			s.mu.Lock()
			done()
			s.mu.Unlock()
		}
	}()
}

// phoneOp is one of setPhoneDisplay's turns (no lock held).
func (s *Session) phoneOp(size *Size) {
	pd := s.d.PhoneDisplays
	key := s.phoneKey()
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	if size == nil {
		s.phoneReclaim.Reset()
		s.phoneError = ""
		if s.d.WindowFits != nil {
			s.d.WindowFits.Release(key, nil)
		}
		if !s.leavePhoneLocked("") {
			s.mu.Unlock()
			if pd != nil {
				pd.Hide(key)
			}
			s.mu.Lock()
			if !s.closed {
				s.sendStatusLocked(nil)
			}
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()
		if pd != nil {
			pd.Hide(key)
		}
		s.mu.Lock()
		s.afterPhoneLeftLocked()
		s.mu.Unlock()
		return
	}
	if pd == nil || s.ownGrabs {
		s.phoneError = "unsupported: only a Mac can make a display at the phone's shape"
		s.sendStatusLocked(nil)
		s.mu.Unlock()
		return
	}
	if s.windowID != nil && s.phoneShown == nil {
		// One window is shown: the picture is that window at its own shape,
		// and a display made now would take its place (the phone asks on
		// every connection, a window chosen included). Kept in phoneWant
		// for when the window goes; the window itself takes the phone's
		// shape instead, so it fills the phone as an app of its own would.
		s.phoneError = ""
		s.sendStatusLocked(nil)
		s.fitWindowLocked(*size)
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()
	info, err := pd.Show(key, sessionPhone{s}, size.W, size.H)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		// The Mac's own display goes on showing; the phone says why.
		s.phoneReclaim.Reset()
		s.phoneError = errMessage(err)
		s.d.Logf("[screen-live] phone display: %s", s.phoneError)
		s.sendStatusLocked(nil)
		return
	}
	if s.closed {
		if s.leaving {
			go pd.Hide(key)
		} else {
			go pd.Release(key, PhoneDisplayRelease)
		}
		return
	}
	s.phoneReclaim.Reset()
	s.phoneError = ""
	prev := s.phoneShown
	if prev == nil {
		s.beforePhone = &beforePhoneDisplay{displayID: copyID(s.displayID), windowID: copyID(s.windowID)}
		s.windowID = nil
		s.window = nil
	}
	shown := *info
	s.phoneShown = &shown
	id := info.ID
	s.displayID = &id
	s.display = s.displayInfo(&id)
	s.displays = s.macDisplays()
	s.sendStatusLocked(nil)
	if prev == nil || prev.ID != info.ID || prev.Width != info.Width || prev.Height != info.Height {
		s.d.Logf("[screen-live] phone display %d: %s×%s for a %s×%s phone", info.ID,
			jsonx.FormatNumber(info.Width), jsonx.FormatNumber(info.Height), jsonx.FormatNumber(size.W), jsonx.FormatNumber(size.H))
		s.moveVideoLocked()
	}
	if prev == nil || prev.ID != info.ID {
		s.dockToPhoneLocked(info.ID)
	}
	s.scheduleLocked(0)
}

// phoneDockAfter: macOS may make a new display the main one a second or
// two after it comes, and the display is put back beside the main one.
const phoneDockAfter = 2500 * time.Millisecond

// dockToPhoneLocked brings the Mac's Dock onto the phone's display (the
// helper's remote_dock): it stays on the main display otherwise, and Fit
// to phone showed a desktop with no Dock (Discord: EC). It goes back to
// the main display by itself when the phone's display goes.
func (s *Session) dockToPhoneLocked(id int64) {
	if !s.macHelper() || s.d.DryRun || s.d.AfterFunc == nil {
		return
	}
	s.d.AfterFunc(phoneDockAfter, func() {
		s.mu.Lock()
		ok := !s.closed && s.phoneShown != nil && s.phoneShown.ID == id
		s.mu.Unlock()
		if !ok {
			return
		}
		a := jsonx.NewObject()
		a.Set("display_id", id)
		if _, err := s.inputCall("remote_dock", a, 5*time.Second); err != nil {
			s.d.Logf("[screen-live] phone display %d: Dock not moved: %s", id, errMessage(err))
		}
	})
}

// fitWindowLocked: the window shown alone, at the phone's shape (the
// helper resizes it; WindowFits puts it back).
func (s *Session) fitWindowLocked(size Size) {
	if s.closed || s.windowID == nil || !s.macHelper() || s.d.WindowFits == nil {
		return
	}
	wid := *s.windowID
	key := s.phoneKey()
	go func() {
		if f := s.d.WindowFits.Fit(key, wid, size.W, size.H); f != nil {
			s.mu.Lock()
			defer s.mu.Unlock()
			if !s.closed {
				s.scheduleLocked(0)
			}
		}
	}()
}

// leavePhoneLocked: back to what showed before the phone's display (why:
// another phone took it, or the Mac's app took it away); false: none shown.
// The display itself goes after (pd.Hide) when no why is given.
func (s *Session) leavePhoneLocked(why string) bool {
	if s.phoneShown == nil {
		return false
	}
	s.phoneShown = nil
	back := s.beforePhone
	s.beforePhone = nil
	if why != "" {
		s.phoneError = why
	}
	if !s.closed {
		list := s.macDisplays()
		s.displayID, s.windowID = nil, nil
		if back != nil {
			s.displayID, s.windowID = copyID(back.displayID), copyID(back.windowID)
		}
		if s.displayID != nil {
			found := false
			for _, d := range list {
				if d.ID == *s.displayID {
					found = true
				}
			}
			if !found {
				s.displayID = nil
			}
		}
		s.window = nil
		s.display = s.displayInfo(s.displayID)
		// The capture leaves the display before it goes.
		s.moveVideoLocked()
	}
	return true
}

func (s *Session) afterPhoneLeftLocked() {
	if s.closed {
		return
	}
	s.displays = s.macDisplays()
	s.sendStatusLocked(nil)
	s.scheduleLocked(0)
}

// moveVideoLocked: the video follows to the display now shown. The
// bridge's own display capture moves on the same connection (the phone
// keeps its last picture until the first of the new display); anything
// else starts the video again.
func (s *Session) moveVideoLocked() {
	if s.rtc == nil {
		return
	}
	w, h := s.videoSourceSize()
	// videoView carries the previous display's fitted picture box on the
	// viewer: onto the opposite orientation it would crush the new display
	// until the viewer lays it out and sends rtc_quality.
	if v := s.videoView; v != nil && w != h && v.W != v.H && (w > h) != (v.W > v.H) {
		s.videoView = nil
	}
	if !s.rtcCaptures {
		// The pump's screenshots follow displayId; the encoder takes the new size as it comes.
		s.refitVideoLocked(false)
		return
	}
	if s.rtcNative && !s.windowMode() && s.windowID == nil {
		l := Limits(w, h, s.videoView, s.videoQuality, s.videoBackground)
		id := s.display.ID
		s.rtc.Update(iabhost.RTCLimits{Display: &id, MaxWidth: intOf(l.Edge), MaxHeight: intOf(l.Edge), Fps: intOf(l.FPS), MaxBitrate: intOf(l.MaxBitrate)})
		return
	}
	s.restartVideoLocked()
}

// bringOntoPhone: a window chosen in the phone's dock comes onto the
// phone's display (no lock held); true when it moved.
func (s *Session) bringOntoPhone(wid int64) bool {
	s.mu.Lock()
	shown := s.phoneShown != nil
	s.mu.Unlock()
	return shown && s.d.PhoneDisplays != nil && s.d.PhoneDisplays.BringWindow(s.phoneKey(), wid)
}

// beginFitFirstLocked: ?fit= — the display at the phone's shape first: the
// first status and picture are of it, or of the Mac's display with why it
// could not be made. The video waits for it too (startRtc).
func (s *Session) beginFitFirstLocked(size Size) {
	s.fitFirst = true
	ready := make(chan struct{})
	s.fitReady = ready
	var wait *timer
	begin := func() {
		if !s.fitFirst {
			return
		}
		s.fitFirst = false
		wait.cancel()
		close(ready)
		if s.closed {
			return
		}
		s.sendStatusLocked(nil)
		s.scheduleLocked(0)
	}
	s.afterLocked(FitFirstWait, &wait, begin)
	s.setPhoneDisplayLocked(&size, begin)
}

// ---- the menu bar and Dock ----

func (s *Session) readMacChromeLocked() {
	mc := s.d.MacChrome
	if mc == nil || s.d.DryRun {
		return
	}
	go func() {
		now := mc.Read()
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.closed || now == nil {
			return
		}
		s.macChromeState = now
		// A window session holds its first status until the capture
		// reports the window's bounds: sending early announces the
		// desktop's size without the window and starts the video early.
		if s.windowID == nil || s.window != nil || s.locked {
			s.sendStatusLocked(nil)
		}
	}()
}

func (s *Session) macChromeMessageLocked(msg *jsonx.Object) {
	mc := s.d.MacChrome
	if mc == nil || s.d.DryRun || s.ownGrabs {
		return
	}
	var want MacChromeWant
	if b, ok := msg.Val("menuBar").(bool); ok {
		want.MenuBar = &b
	}
	if b, ok := msg.Val("dock").(bool); ok {
		want.Dock = &b
	}
	go func() {
		now, err := mc.Set(want)
		s.mu.Lock()
		defer s.mu.Unlock()
		if err != nil {
			s.sendErrorLocked(errMessage(err), true, "", false)
			return
		}
		if s.closed || now == nil {
			return
		}
		s.macChromeState = now
		s.sendStatusLocked(nil)
	}()
}

// macChromeRestoreLater: the last phone left; the Mac's own settings come back.
func (h *Hub) macChromeRestoreLater(leaving bool) {
	mc := h.d.MacChrome
	h.mu.Lock()
	defer h.mu.Unlock()
	if mc == nil || h.liveSockets > 0 || !mc.Changed() {
		return
	}
	h.macChromeRestore.cancel()
	delay := macChromeRestoreAfter
	if leaving {
		// The page closed for good, or the phone is gone: no socket is coming back.
		delay = macChromeLeaveAfter
	}
	t := &timer{}
	h.macChromeRestore = t
	t.stop = h.d.AfterFunc(delay, func() {
		h.mu.Lock()
		if h.macChromeRestore != t {
			h.mu.Unlock()
			return
		}
		h.macChromeRestore = nil
		live := h.liveSockets
		h.mu.Unlock()
		if live == 0 {
			if err := mc.Restore(); err != nil {
				h.d.Logf("[screen-live] menu bar/Dock not restored: %s", errMessage(err))
			}
		}
	})
}

// ---- the privacy screen ----

func (s *Session) privacyOn() bool { return s.d.Privacy != nil && !s.d.DryRun }

func (s *Session) subscribePrivacyLocked() {
	if s.d.Privacy == nil {
		return
	}
	// The state as this phone last heard it: a change (lifted at the
	// computer, unsupported) is sent on its own.
	s.unsubscribePrivacy = s.d.Privacy.Subscribe(func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.closed || s.privacySent == nil || s.d.Privacy.StateFor(s) == *s.privacySent {
			return
		}
		if s.windowID == nil || s.window != nil || s.locked {
			s.sendStatusLocked(nil)
		}
	})
}

func (s *Session) privacyMessageLocked(msg *jsonx.Object) {
	on, ok := msg.Val("on").(bool)
	if !s.privacyOn() || !ok {
		return
	}
	// Set tells every socket (this one too) under their own locks.
	go func() {
		s.d.Privacy.Set(s, on)
		s.mu.Lock()
		defer s.mu.Unlock()
		if !s.closed {
			s.sendStatusLocked(nil)
		}
	}()
}

// phoneStatusLocked adds the phone display's, the menu bar's and the
// privacy screen's fields to a status (before its error, as Node's).
func (s *Session) phoneStatusLocked(o *jsonx.Object) {
	if !s.ownGrabs {
		o.Set("phoneDisplay", s.phoneShown != nil)
	}
	if s.macHelper() {
		o.Set("mediaKeys", true)
	}
	if s.phoneError != "" {
		o.Set("phoneDisplayError", s.phoneError)
	}
	if c := s.macChromeState; c != nil {
		o.Set("macChrome", obj("menuBar", c.MenuBar, "dock", c.Dock))
	}
}

// endPhoneLocked: the session's share goes as it ends.
func (s *Session) endPhoneLocked() {
	if s.unsubscribePrivacy != nil {
		s.unsubscribePrivacy()
		s.unsubscribePrivacy = nil
	}
	if p := s.d.Privacy; p != nil {
		if s.leaving {
			go p.Release(s)
		} else {
			go p.ReleaseLater(s, PrivacyDropHold)
		}
	}
}

// endPhoneDisplayLocked: an explicit Disconnect, or a phone gone silent,
// removes the phone's display at once; an unplanned drop keeps it a few
// seconds so reconnecting reuses it. A window it fitted goes back.
func (s *Session) endPhoneDisplayLocked(lastSocket bool) {
	s.phoneWant = nil
	s.phoneShown = nil
	key := s.phoneKey()
	if pd := s.d.PhoneDisplays; pd != nil {
		if s.leaving {
			if lastSocket {
				go pd.HideAll()
			} else {
				go pd.Hide(key)
			}
		} else {
			go pd.Release(key, PhoneDisplayRelease)
		}
	}
	if s.d.WindowFits != nil {
		s.d.WindowFits.Release(key, nil)
	}
}
