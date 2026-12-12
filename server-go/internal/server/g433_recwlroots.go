package server

import (
	"github.com/yetone/alma/server-go/internal/activity/recorder"
	"github.com/yetone/alma/server-go/internal/linuxscreen"
)

// recWlroots is the recorder's view of this session's compositor (G433):
// grim's picture and the focused window on Hyprland, Sway, niri and other
// wlr-screencopy compositors.
type recWlroots struct{ *linuxscreen.Tools }

func (w recWlroots) ActiveWindow() (appName, title string, ok bool) {
	a := w.Tools.ActiveWindow()
	if a == nil {
		return "", "", false
	}
	return a.AppName, a.Title, true
}

// recorderWlroots is the recorder's compositor on Linux (t, or the
// session's own tools when nil), nil elsewhere.
func recorderWlroots(goos string, t *linuxscreen.Tools) recorder.Wlroots {
	if goos != "linux" {
		return nil
	}
	if t == nil {
		t = &linuxscreen.Tools{}
	}
	return recWlroots{t}
}
