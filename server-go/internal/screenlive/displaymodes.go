package screenlive

import (
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// The shown display's resolution, read and changed from the viewer (the
// desktop's Remote Screen menu): the helper's display_modes and
// set_display_mode (computer-use DisplayModes.swift).
//
//	viewer -> server : {type:"display_modes"}                       asks for the list
//	viewer -> server : {type:"display_mode", width, height, hidpi?} sets one (points)
//	server -> viewer : {type:"display_modes", displayId, modes:[{width, height, pixelWidth, pixelHeight, hidpi, current}]}
//
// An older helper answers neither: the viewer hears nothing and offers none.

const (
	displayModesTimeout   = 4 * time.Second
	setDisplayModeTimeout = 10 * time.Second
)

// displayModesAvailable: the shown display is the Mac's own (not the
// phone's), and its helper can change it.
func (s *Session) displayModesAvailable() bool {
	if !s.macHelper() || s.d.DryRun || !s.display.HasID || s.windowMode() {
		return false
	}
	return s.phoneShown == nil || s.phoneShown.ID != s.display.ID
}

// displayModesJSON is the helper's answer as the viewer reads it (nil: none to offer).
func displayModesJSON(raw any) *jsonx.Object {
	r, _ := jsonx.AsObject(raw)
	if r == nil {
		return nil
	}
	list, _ := r.Val("modes").([]any)
	modes := make([]any, 0, len(list))
	for _, v := range list {
		m, _ := jsonx.AsObject(v)
		if m == nil || num(m.Val("width")) <= 0 || num(m.Val("height")) <= 0 {
			continue
		}
		modes = append(modes, obj(
			"width", num(m.Val("width")), "height", num(m.Val("height")),
			"pixelWidth", num(m.Val("pixel_width")), "pixelHeight", num(m.Val("pixel_height")),
			"hidpi", m.Val("hidpi") == true, "current", m.Val("current") == true,
		))
	}
	if len(modes) == 0 {
		return nil
	}
	return obj("type", "display_modes", "displayId", num(r.Val("display_id")), "modes", modes)
}

func (s *Session) displayModesMessageLocked(msg *jsonx.Object) {
	if !s.displayModesAvailable() {
		return
	}
	id := s.display.ID
	set := msg.Val("type") == "display_mode"
	var args *jsonx.Object
	if set {
		w, h := num(msg.Val("width")), num(msg.Val("height"))
		if w <= 0 || h <= 0 {
			return
		}
		args = obj("display_id", id, "width", jsRound(w), "height", jsRound(h))
		if b, ok := msg.Val("hidpi").(bool); ok {
			args.Set("hidpi", b)
		}
	} else {
		args = obj("display_id", id)
	}
	go func() {
		var r any
		var err error
		if set {
			r, err = s.call("", "set_display_mode", args, setDisplayModeTimeout)
		} else {
			r, err = s.call("", "display_modes", args, displayModesTimeout)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.closed {
			return
		}
		if err != nil {
			// Asked for the list: an older helper without it says nothing.
			if set {
				s.sendErrorLocked(errMessage(err), true, "", false)
			}
			return
		}
		if set {
			s.d.Logf("[screen-live] display %d set to %s×%s points", id, jsonx.FormatNumber(num(args.Val("width"))), jsonx.FormatNumber(num(args.Val("height"))))
			// The picture takes the new size now, not at the next pulse.
			s.noteDisplayModeLocked()
		}
		if o := displayModesJSON(r); o != nil {
			s.sendLocked(o)
		}
	}()
}
