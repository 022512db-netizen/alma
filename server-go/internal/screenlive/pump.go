package screenlive

import (
	"encoding/base64"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// The helper's screenshot pump (screen-live.ts tick): one capture at a
// time, about 8 a second, slower while the phone has not drawn the last.

// scheduleLocked arms the pump unless it is armed already.
func (s *Session) scheduleLocked(d time.Duration) {
	if s.closed || s.pump != nil {
		return
	}
	if d < 0 {
		d = 0
	}
	s.afterLocked(d, &s.pump, s.tickLocked)
}

// backgroundParkedLocked: the phone has been in the background for
// BackgroundPark, and the Mac's screen is not captured for it.
func (s *Session) backgroundParkedLocked() bool {
	return s.videoBackground && !s.backgroundAt.IsZero() && s.now().Sub(s.backgroundAt) >= BackgroundPark
}

// videoSourceSize: the shown window's (or display's) pixels.
func (s *Session) videoSourceSize() (w, h float64) {
	if s.windowMode() {
		id := s.window.DisplayID
		scale := s.displayInfo(&id).Scale
		if scale == 0 {
			scale = 1
		}
		return jsRound(s.window.Width * scale), jsRound(s.window.Height * scale)
	}
	scale := s.display.Scale
	if scale == 0 {
		scale = 1
	}
	return jsRound(s.display.Width * scale), jsRound(s.display.Height * scale)
}

func (s *Session) tickLocked() {
	if s.closed || s.pumpBusy || s.fitFirst {
		return
	}
	// Nobody looks: the phone has been in the background a while.
	if s.backgroundParkedLocked() {
		s.scheduleLocked(time.Second)
		return
	}
	// The computer's own screen, until opened, has nothing to grab;
	// opening it schedules the pump (or the status says why it can't).
	if s.ownGrabs && s.own == nil {
		return
	}
	if s.rtcConnected && s.rtcNative {
		if s.own != nil && s.windowID == nil {
			s.ownProbeLocked()
			return
		}
		// The video streams the display; look in now and then on the
		// window it shows, in case it moved, changed size or closed.
		if s.own == nil && s.windowID != nil && !s.locked {
			s.pumpBusy = true
			wid := *s.windowID
			args := obj("out", s.tmpPath, "window_id", wid, "max_width", float64(windowProbeWidth), "quality", 0.3)
			s.unlocked(func() {
				r, err := s.call("", "shot_window", args, 30*time.Second)
				s.mu.Lock()
				s.pumpBusy = false
				if err == nil {
					if o, _ := jsonx.AsObject(r); o != nil {
						s.noteWindowLocked(o.Val("window"))
					}
				} else if IsWindowClosed(err) {
					s.windowGoneLocked()
				}
				s.scheduleLocked(jpegInterval * 4)
				s.mu.Unlock()
			})
			return
		}
		s.scheduleLocked(jpegInterval * 4)
		return
	}
	if s.d.SinceComputerUseAction() < yieldToAction {
		s.scheduleLocked(80 * time.Millisecond)
		return
	}
	if !s.rtcConnected && !s.flow.CanSend(s.conn.Buffered()) {
		// The frames on their way are not drawn yet: capture once they
		// are, so what goes next is the screen as it is then.
		s.scheduleLocked(40 * time.Millisecond)
		return
	}
	s.pumpBusy = true
	startedAt := s.now()
	srcW, srcH := s.videoSourceSize()
	viewerWidth := ViewerFrameWidth(srcW, srcH, s.videoView, s.videoQuality)
	maxWidth, quality := GrabCaptureParams(GrabParams{RTCConnected: s.rtcConnected, Tier: s.flow.Tier(), ViewerWidth: viewerWidth, Preset: s.videoQuality})
	if s.own != nil {
		shoot, window := s.ownShotLocked(maxWidth, quality)
		honors := s.own.HonorsCursor
		s.unlocked(func() {
			frame, win, err := shoot()
			s.mu.Lock()
			defer s.mu.Unlock()
			if err == nil && frame == nil {
				err = errors.New("The Alma app sent no picture")
			}
			if err != nil {
				s.captureFailedLocked(err)
				return
			}
			if window && win != nil {
				s.noteWindowLocked(win)
			}
			if honors {
				s.noteShotCursorLocked(true)
			}
			s.shotLandedLocked(frame, startedAt)
		})
		return
	}
	var cmd string
	var args *jsonx.Object
	window := s.windowID != nil && !s.locked
	if window {
		cmd = "shot_window"
		args = obj("out", s.tmpPath, "window_id", *s.windowID, "max_width", maxWidth, "quality", quality, "inline", true)
	} else {
		cmd = "shot_display"
		args = obj("out", s.tmpPath, "max_width", maxWidth, "quality", quality)
		if s.displayID != nil {
			args.Set("display_id", *s.displayID)
		}
		args.Set("shows_cursor", s.cursorPlan().ShotCursor)
		args.Set("inline", true)
	}
	s.unlocked(func() {
		r, err := s.call("", cmd, args, liveShotTimeout)
		var frame *Frame
		o, _ := jsonx.AsObject(r)
		if err == nil {
			frame, err = s.frameOf(o)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if err != nil {
			s.captureFailedLocked(err)
			return
		}
		if window {
			s.noteWindowLocked(o.Val("window"))
			// A window's shot never has the cursor in it.
			s.noteShotCursorLocked(true)
		} else {
			// An older helper (or the lock screen's capture) never says: the cursor is in.
			_, says := o.Val("shows_cursor").(bool)
			s.noteShotCursorLocked(says)
		}
		s.shotLandedLocked(frame, startedAt)
	})
}

// shotLandedLocked: a picture came; a computer locked at its desk is back.
func (s *Session) shotLandedLocked(frame *Frame, startedAt time.Time) {
	s.captureFailures = 0
	s.hasReported = false
	s.reportedFailure = ""
	if s.lockedAtComputer != "" {
		s.lockedAtComputer = ""
		s.lastSentData = ""
		s.notePhoneUnlockLocked()
		s.d.Logf("[screen-live] the computer was unlocked: the picture is back")
		s.hub.noteDiag("unlocked at the computer", s.id)
		s.sendStatusLocked(nil)
	}
	if !s.closed {
		s.onFrameLocked(frame)
	}
	s.pumpBusy = false
	s.scheduleLocked(jpegInterval - s.now().Sub(startedAt))
}

// unlocked runs f in its own goroutine (an await): f takes mu itself.
func (s *Session) unlocked(f func()) { go f() }

// frameOf: the picture a shot answered with, inline or in its file.
func (s *Session) frameOf(o *jsonx.Object) (*Frame, error) {
	if o == nil {
		return nil, errors.New("The computer-use helper sent no picture")
	}
	data, ok := o.Val("data").(string)
	if !ok {
		b, err := s.d.ReadFile(jsonx.ToString(o.Val("path")))
		if err != nil {
			return nil, err
		}
		data = base64.StdEncoding.EncodeToString(b)
	}
	return &Frame{Data: data, Width: num(o.Val("width")), Height: num(o.Val("height"))}, nil
}

func (s *Session) captureFailedLocked(err error) {
	if IsWindowClosed(err) {
		s.pumpBusy = false
		s.windowGoneLocked()
		s.scheduleLocked(0)
		return
	}
	var he *HelperError
	if s.closed || (errors.As(err, &he) && he.Code == "aborted") {
		s.pumpBusy = false
		return
	}
	s.captureFailures++
	retryable := errors.As(err, &he) && he.Retryable
	if retryable && s.captureFailures == 1 {
		// A capture that timed out, or lost its connection, says nothing
		// about the next one: try again at once before the phone hears of it.
		s.d.Logf("[screen-live] capture failed, retrying: %s", errMessage(err))
		s.pumpBusy = false
		s.scheduleLocked(0)
		return
	}
	ce := CaptureErrorFor(err)
	raw := err.Error()
	first := 1
	if retryable {
		first = 2
	}
	if s.captureFailures == first || (s.captureFailures > 1 && (!s.hasReported || raw != s.reportedFailure)) {
		s.reportedFailure, s.hasReported = raw, true
		// A window that never captured has sent no status yet.
		if s.windowID != nil && s.window == nil {
			s.sendStatusLocked(nil)
		}
		s.d.Logf("[screen-live] capture failed: %s", raw)
		s.hub.noteDiag("capture failed: "+raw, s.id)
		s.sendErrorLocked(ce.Message, true, ce.Code, ce.HasRetryable && ce.Retryable)
	}
	if ce.Code == "locked" && s.lockedAtComputer == "" && !s.locked {
		s.notOursToRelockLocked()
		s.lockedAtComputer = ce.Message
		s.d.Logf("[screen-live] the computer is locked: the phone is told to unlock it there")
		s.sendStatusLocked(nil)
	}
	s.pumpBusy = false
	// Locked: look again every second, so the picture is back as soon as
	// it is unlocked at the computer.
	if s.lockedAtComputer != "" {
		s.scheduleLocked(time.Second)
		return
	}
	s.scheduleLocked(time.Duration(math.Min(5000, 500*float64(s.captureFailures))) * time.Millisecond)
}

func decodeB64(s string) ([]byte, error) {
	if b, err := base64.StdEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.RawStdEncoding.DecodeString(strings.TrimRight(s, "="))
}
