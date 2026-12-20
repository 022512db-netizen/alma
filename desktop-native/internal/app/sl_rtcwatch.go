package app

// The capture watchdog of a display session (sl_rtcbridge.go). The phone's
// picture froze for good whenever ScreenCaptureKit's stream ended or went
// quiet under a live peer connection: the stream's stop was only logged,
// the connection stayed up, and the phone kept the last picture with
// nothing to say it was old (postmortem 351). A still screen hands no new
// frames either, so silence alone proves nothing; the watchdog asks:
//
//   - a capture that says it stopped is started again at once;
//   - a stream that handed nothing at all (not even an unchanged repeat,
//     SlSampleClock) for slProbeAfter, or input from the phone that brought
//     no new picture within slInputAnswer, is asked for one (Refresh);
//   - a stream that still hands nothing slProbeAnswer after being asked is
//     dead: it is stopped and started again, with the same options;
//   - a display that is gone (unplugged, a virtual display taken away) is
//     not tried again and again: the capture moves to the main display at
//     once and the server hears of it ({t:'source', display, lost}), where
//     the phone froze on the last picture for good before.
//
// Each restart is logged ("watchdog: …") and counted in the session's
// stats (captureRestarts), with the picture's age (captureAgeMs).
//
// Restarts back off: each one waits twice as long after the last as the
// one before it did (1 s, 2 s, 4 s … slRestartBackoffMax), until the
// capture has gone slRestartCalm without needing one. A restart that
// started fine proved nothing: under a loaded Mac ScreenCaptureKit's
// updateConfiguration timed out (10 s), the watchdog restarted the stream,
// the new one timed out alike, and a restart (a stop and a start, each up
// to 10 s on its queue) every 15 s for as long as the phone stayed
// connected kept the Mac as loaded as it found it. A restart asked for
// before its wait is up waits (one log line), and the stream is not asked
// for pictures meanwhile. A viewer that doesn't look (slHidden) has its
// still stream left unasked too.

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

const (
	slWatchTick = 500 * time.Millisecond
	// slProbeAfter is how long a stream may hand nothing before it is
	// asked for a picture; each answered ask doubles it, to slProbeMax, so
	// a still screen costs a refresh now and then, not every few seconds.
	slProbeAfter = 4 * time.Second
	slProbeMax   = 30 * time.Second
	// slProbeAnswer: an asked stream that hands nothing within this is dead.
	slProbeAnswer = 2500 * time.Millisecond
	// slInputAnswer: the phone clicked or typed and nothing came back
	// within this (the sender asked once already, at z4InputWatch).
	slInputAnswer = 1500 * time.Millisecond
	// slRestartBackoffMax caps the wait between restarts; slRetryMax the
	// wait before a failed start is tried again (a start that fails is
	// cheap, and the phone has no picture until one doesn't).
	// slRestartCalm: a capture that needed no restart for this long starts
	// the backoff over.
	slRestartBackoffMax = 2 * time.Minute
	slRetryMax          = 10 * time.Second
	slRestartCalm       = 5 * time.Minute
	// slCaptureLostFailAfter: if a stopped capture cannot be restarted within
	// this window under a connected peer, fail the video session so the server
	// falls back to JPEG and rebuilds cleanly.
	slCaptureLostFailAfter = 10 * time.Second
	// slHiddenPark: a viewer that hasn't looked for this long (a phone in
	// the background or locked with the Screen page open) has its capture
	// stopped until it looks again. An Android phone keeps its connection
	// in the background, so the Mac went on capturing at slHiddenFPS for
	// as long as it stayed there, and macOS showed the screen as shared
	// all the while (Discord: JoeyBase). The server's pump parks alike
	// (screenlive.BackgroundPark).
	slHiddenPark = 30 * time.Second
)

// slWatch is a display session's watchdog state (slBridgeSess.mu).
type slWatch struct {
	opts herdr.SlCaptureOptions
	// gen numbers the capture: a stop said by a capture already replaced
	// is not news.
	gen           int
	connected     bool
	frameAt       time.Time // the last picture handed to the sender
	inputAt       time.Time // the phone's last input over the data channel
	askedAt       time.Time // when the stream was asked for a picture; zero: not asked
	probeAfter    time.Duration
	restarting    bool
	retryAt       time.Time // a failed restart is tried again then
	capLostAt     time.Time // when s.cap became nil while connected
	capLostFailed bool
	backoff       time.Duration
	restarts      int
	// lastRestart: when the last restart began; nextRestart: the next may
	// not begin before (backoff). pending: why a restart asked for too
	// soon waits for nextRestart (pendingGen: of that capture).
	lastRestart time.Time
	nextRestart time.Time
	pending     string
	pendingGen  int
	// hidden: the viewer doesn't look (slHidden): a still stream is left
	// unasked.
	hidden bool
	// hiddenAt: when the viewer stopped looking; parked: its capture was
	// stopped for it (slHiddenPark), and starts again when it looks.
	hiddenAt time.Time
	parked   bool
	stop     chan struct{}
	// encLong: the encoder refused a bigger picture (Z4RTCHandlers.TooBig),
	// so every box the capture is given is held to this many px a side;
	// 0: no limit.
	encLong int
}

// fit is the box mw×mh held to what the encoder takes (s.mu held); a
// box of 0 (the capture's default) becomes encLong square.
func (w *slWatch) fit(mw, mh int) (int, int) {
	if w.encLong <= 0 {
		return mw, mh
	}
	if mw <= 0 || mh <= 0 {
		return w.encLong, w.encLong
	}
	return min(mw, w.encLong), min(mh, w.encLong)
}

// encoderRefused: the encoder refused the capture's picture size (an AMD
// Mac's VideoToolbox makes no 1806×3840 for a tall phone display, so the
// phone fell back to the Mac's own screen and its clicks went nowhere;
// Discord: fengweilin). The capture is held to long px a side from now
// on, reconfigured in place where it can be, restarted where not.
func (b *slBridge) encoderRefused(s *slBridgeSess, long int) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.w.encLong = long
	s.w.opts.MaxW, s.w.opts.MaxH = s.w.fit(s.w.opts.MaxW, s.w.opts.MaxH)
	o, cp, gen := s.w.opts, s.cap, s.w.gen
	s.mu.Unlock()
	b.log(s.id, "the encoder refuses the capture's size: holding it to "+strconv.Itoa(long)+" px a side")
	if r, ok := cp.(herdr.SlReconfigurer); ok {
		err := r.Reconfigure(o.MaxW, o.MaxH, o.FPS, 0, 0)
		if err == nil {
			if w, h := cp.Size(); w > 0 && h > 0 {
				src := map[string]any{"t": "source", "id": s.id, "kind": "display", "audio": cp.Audio(), "width": w, "height": h}
				if _, ok := cp.(herdr.SlCursorHider); ok {
					src["hidesCursor"] = true
				}
				b.send(src)
			}
			return
		}
		b.log(s.id, "display capture update: "+err.Error())
	}
	b.restartCapture(s, gen, "the encoder refuses its size")
}

// now is the watchdog's clock (tests set it).
func (b *slBridge) clock() time.Time {
	if b.now != nil {
		return b.now()
	}
	return time.Now()
}

// startCapture starts s's capture with o, numbered so a stop it says later
// can be told from an older capture's (s.mu not held).
func (b *slBridge) startCapture(s *slBridgeSess, o herdr.SlCaptureOptions) (herdr.SlCapture, error) {
	s.mu.Lock()
	s.w.gen++
	gen := s.w.gen
	s.mu.Unlock()
	o.Stopped = func(err error) {
		msg := "the capture stopped"
		if err != nil {
			msg = err.Error()
		}
		b.log(s.id, "display capture ended: "+msg)
		b.restartCapture(s, gen, "the capture ended ("+msg+")")
	}
	return b.capture(o)
}

// watch runs s's watchdog until the session closes (tests that set
// manualWatch call check themselves).
func (b *slBridge) watch(s *slBridgeSess) {
	if b.manualWatch {
		return
	}
	t := time.NewTicker(slWatchTick)
	defer t.Stop()
	for {
		select {
		case <-s.w.stop:
			return
		case <-t.C:
			b.check(s)
		}
	}
}

// check is one look at s's capture.
func (b *slBridge) check(s *slBridgeSess) {
	now := b.clock()
	s.mu.Lock()
	w := &s.w
	if s.closed || w.restarting || w.parked {
		s.mu.Unlock()
		return
	}
	if w.hidden && !w.hiddenAt.IsZero() && now.Sub(w.hiddenAt) >= slHiddenPark && s.cap != nil {
		b.parkLocked(s)
		return
	}
	if !w.connected {
		s.mu.Unlock()
		return
	}
	cp := s.cap
	if cp == nil {
		// The last restart failed: again, once its wait is up.
		if w.capLostAt.IsZero() {
			w.capLostAt = now
		}
		failNow := !w.capLostFailed && now.Sub(w.capLostAt) >= slCaptureLostFailAfter
		if failNow {
			w.capLostFailed = true
		}
		lostFor := now.Sub(w.capLostAt)
		due := !w.retryAt.IsZero() && !now.Before(w.retryAt)
		gen := w.gen
		s.mu.Unlock()
		if failNow {
			b.log(s.id, "watchdog: capture unavailable for "+slDur(lostFor)+"; dropping video")
			b.send(map[string]any{"t": "state", "id": s.id, "state": "failed"})
		}
		if due {
			b.restartCapture(s, gen, "the last restart failed")
		}
		return
	}
	if w.pending != "" {
		// A restart waits for its backoff; nothing is asked meanwhile.
		why, gen := w.pending, w.pendingGen
		due := !now.Before(w.nextRestart)
		s.mu.Unlock()
		if due {
			b.restartCapture(s, gen, why)
		}
		return
	}
	if w.hidden && w.askedAt.IsZero() {
		s.mu.Unlock()
		return
	}
	last := w.frameAt
	if sc, ok := cp.(herdr.SlSampleClock); ok {
		if at := sc.LastSample(); at.After(last) {
			last = at
		}
	}
	if !w.askedAt.IsZero() {
		if !last.Before(w.askedAt) {
			// Answered: alive. Ask less often while it stays still.
			w.askedAt = time.Time{}
			w.probeAfter = min(w.probeAfter*2, slProbeMax)
			s.mu.Unlock()
			return
		}
		if now.Sub(w.askedAt) < slProbeAnswer {
			s.mu.Unlock()
			return
		}
		why := "no picture " + slDur(now.Sub(w.askedAt)) + " after asking for one (" + slDur(now.Sub(last)) + " since the last)"
		gen := w.gen
		s.mu.Unlock()
		b.restartCapture(s, gen, why)
		return
	}
	why := ""
	switch {
	// Compare inputAt against w.frameAt (actual delivered frames), not
	// LastSample(), so a capture emitting only idle frames after a click is
	// still refreshed.
	case w.inputAt.After(w.frameAt) && now.Sub(w.inputAt) >= slInputAnswer:
		why = "the phone's input brought no picture"
	case now.Sub(last) >= w.probeAfter:
		why = "quiet for " + slDur(now.Sub(last))
	}
	if why == "" {
		s.mu.Unlock()
		return
	}
	w.askedAt = now
	gen := w.gen
	s.mu.Unlock()
	r, ok := cp.(herdr.SlRefresher)
	if !ok {
		return // nothing to ask; a stop it says still restarts it
	}
	go func() {
		if err := r.Refresh(); err != nil {
			b.log(s.id, "watchdog: asking the capture for a picture ("+why+") failed: "+err.Error())
			b.restartCapture(s, gen, "refresh failed: "+err.Error())
		}
	}()
}

// restartCapture stops capture gen of s (when it is still the current one)
// and starts a new one with the same options; the sender carries on with
// the new pictures, so the phone's connection stays as it is.
func (b *slBridge) restartCapture(s *slBridgeSess, gen int, why string) {
	now := b.clock()
	s.mu.Lock()
	w := &s.w
	if s.closed || w.restarting || w.parked || gen != w.gen {
		s.mu.Unlock()
		return
	}
	if s.cap != nil && now.Before(w.nextRestart) {
		// Too soon after the last: it waits (check runs it when due).
		first := w.pending == ""
		w.pending, w.pendingGen = why, gen
		wait, since := w.nextRestart.Sub(now), now.Sub(w.lastRestart)
		s.mu.Unlock()
		if first {
			b.log(s.id, "watchdog: "+why+": restarting the capture in "+slDur(wait)+" (the last restart was "+slDur(since)+" ago)")
		}
		return
	}
	w.pending = ""
	if !w.lastRestart.IsZero() && now.Sub(w.lastRestart) >= slRestartCalm {
		w.backoff = 0
	}
	w.backoff = min(max(w.backoff*2, time.Second), slRestartBackoffMax)
	w.lastRestart, w.nextRestart = now, now.Add(w.backoff)
	w.restarting = true
	w.restarts++
	n := w.restarts
	old := s.cap
	s.cap = nil
	o := w.opts
	s.mu.Unlock()
	b.log(s.id, "watchdog: "+why+": restarting the capture (#"+strconv.Itoa(n)+")")
	go func() {
		start := time.Now()
		if old != nil {
			old.Stop()
		}
		cp, err := b.startCapture(s, o)
		lost := uint32(0)
		if err != nil && errors.Is(err, herdr.ErrSlSourceGone) && o.DisplayID != 0 && b.mainDisplay != nil {
			if m := b.mainDisplay(); m != 0 && m != o.DisplayID {
				b.log(s.id, fmt.Sprintf("watchdog: display %d is gone: moving to display %d", o.DisplayID, m))
				lost = o.DisplayID
				o.DisplayID, o.WindowID = m, 0
				cp, err = b.startCapture(s, o)
			}
		}
		now := b.clock()
		s.mu.Lock()
		w.restarting = false
		w.askedAt = time.Time{}
		if s.closed {
			s.mu.Unlock()
			if cp != nil {
				cp.Stop()
			}
			return
		}
		if err != nil {
			wait := min(w.backoff, slRetryMax)
			w.retryAt = now.Add(wait)
			s.mu.Unlock()
			b.log(s.id, "watchdog: restarting the capture failed: "+err.Error()+"; again in "+slDur(wait))
			return
		}
		s.cap = cp
		if lost != 0 {
			w.opts = o // restarts from here on capture the display it moved to
		}
		rtc := s.rtc
		w.retryAt = time.Time{} // the backoff stays until it is calm
		w.capLostAt, w.capLostFailed = time.Time{}, false
		// The new stream gets its own grace before it is asked.
		w.frameAt = now
		w.probeAfter = slProbeAfter
		s.mu.Unlock()
		b.log(s.id, "watchdog: capture restarted in "+slDur(time.Since(start)))
		if lost == 0 {
			return
		}
		cw, ch := cp.Size()
		if rtc != nil {
			rtc.SetLimits(herdr.Z4RTCLimits{MaxW: cw, MaxH: ch, FPS: o.FPS})
		}
		src := map[string]any{"t": "source", "id": s.id, "kind": "display", "audio": cp.Audio(), "width": cw, "height": ch, "display": o.DisplayID, "lost": lost}
		if _, ok := cp.(herdr.SlCursorHider); ok {
			src["hidesCursor"] = true
		}
		b.send(src)
	}()
}

// parkLocked stops s's capture: nobody has looked for slHiddenPark
// (s.mu held; unlocks it).
func (b *slBridge) parkLocked(s *slBridgeSess) {
	w := &s.w
	cp := s.cap
	s.cap = nil
	w.parked = true
	w.gen++ // the stop it says is not news
	w.askedAt, w.pending = time.Time{}, ""
	hiddenFor := b.clock().Sub(w.hiddenAt)
	s.mu.Unlock()
	b.log(s.id, "display capture: the viewer has not looked for "+slDur(hiddenFor)+": stopped until it does")
	cp.Stop()
}

// unpark starts s's parked capture again: the viewer looks.
func (b *slBridge) unpark(s *slBridgeSess) {
	s.mu.Lock()
	w := &s.w
	if s.closed || !w.parked {
		s.mu.Unlock()
		return
	}
	w.parked = false
	w.restarting = true
	o := w.opts
	s.mu.Unlock()
	go func() {
		start := time.Now()
		cp, err := b.startCapture(s, o)
		now := b.clock()
		s.mu.Lock()
		w.restarting = false
		if s.closed {
			s.mu.Unlock()
			if cp != nil {
				cp.Stop()
			}
			return
		}
		if err != nil {
			// The watchdog tries again (check: no capture, retry due).
			w.retryAt = now
			s.mu.Unlock()
			b.log(s.id, "display capture: starting again for the viewer failed: "+err.Error())
			return
		}
		s.cap = cp
		w.retryAt = time.Time{}
		w.capLostAt, w.capLostFailed = time.Time{}, false
		w.frameAt = now
		w.probeAfter = slProbeAfter
		rtc := s.rtc
		s.mu.Unlock()
		b.log(s.id, "display capture: the viewer looks again; started in "+slDur(time.Since(start)))
		if rtc != nil {
			rtc.ForceKeyframe()
		}
	}()
}

// noteFrame: the capture handed a picture (s.mu held).
func (w *slWatch) noteFrame(now time.Time) {
	if w.askedAt.IsZero() {
		// A picture nobody asked for: the screen is moving, ask early again
		// once it stops.
		w.probeAfter = slProbeAfter
	}
	w.frameAt = now
}

func slDur(d time.Duration) string {
	if d < time.Second {
		return d.Round(time.Millisecond).String()
	}
	return d.Round(100 * time.Millisecond).String()
}
