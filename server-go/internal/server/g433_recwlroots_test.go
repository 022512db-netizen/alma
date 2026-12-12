package server

import (
	"errors"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/linuxscreen"
)

// TestG433RecorderWlroots: Linux hands the recorder the compositor (its
// focused window through hyprctl here, a fake Run); elsewhere it has none.
func TestG433RecorderWlroots(t *testing.T) {
	if recorderWlroots("darwin", nil) != nil || recorderWlroots("windows", nil) != nil {
		t.Fatal("a compositor off Linux")
	}
	env := map[string]string{"WAYLAND_DISPLAY": "wayland-1", "HYPRLAND_INSTANCE_SIGNATURE": "x"}
	reply := `{"class":"kitty","title":"vim"}`
	var asked []string
	tools := &linuxscreen.Tools{
		Getenv: func(k string) string { return env[k] },
		Run: func(tool string, args []string, _ time.Duration) ([]byte, error) {
			asked = append(asked, tool)
			if tool != "hyprctl" {
				return nil, errors.New("not here")
			}
			return []byte(reply), nil
		},
	}
	w := recorderWlroots("linux", tools)
	if w == nil || w.Compositor() != "hyprland" {
		t.Fatal("no compositor on Hyprland")
	}
	app, title, ok := w.ActiveWindow()
	if !ok || app != "kitty" || title != "vim" {
		t.Fatalf("active window %q %q %v", app, title, ok)
	}
	reply = `{}`
	if _, _, ok := w.ActiveWindow(); ok {
		t.Fatal("a window with nothing focused")
	}
	if len(asked) != 2 {
		t.Fatalf("tools run: %v", asked)
	}
}
