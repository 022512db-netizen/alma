package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

func TestFa1Standalone(t *testing.T) {
	for n, want := range map[string]bool{
		"Task": true, "task": false,
		"AttemptCompletion": true, "Bash": false, "Read": false,
	} {
		if got := fa1Standalone(n); got != want {
			t.Errorf("fa1Standalone(%q) = %v, want %v", n, got, want)
		}
	}
}

func TestFa1LabelDelKey(t *testing.T) {
	l := &uiSLabels{}
	lb := &api.UISThreadLabel{}
	if k := fa1LabelDelKey(l, "deleteLabelDesc"); k != "settings.ui.deleteLabelDesc" {
		t.Errorf("no label: %s", k)
	}
	l.del = lb
	if k := fa1LabelDelKey(l, "deleteLabelDesc"); k != "settings.ui.deleteLabelDesc" {
		t.Errorf("settings delete: %s", k)
	}
	fa1GTDLabelDel(l, lb)
	if k := fa1LabelDelKey(l, "deleteLabelDesc"); k != "sidebar.gtd.deleteLabelDesc" {
		t.Errorf("sidebar delete: %s", k)
	}
	l.del = &api.UISThreadLabel{}
	if k := fa1LabelDelKey(l, "deleteLabelTitle"); k != "settings.ui.deleteLabelTitle" {
		t.Errorf("another label from settings: %s", k)
	}
}

func TestFa1ErrorSubmit(t *testing.T) {
	p := theme.Light()
	bg, fg := fa1ErrorSubmit(p, false, false)
	if bg != p.Destructive.Alpha(0.1) || fg != p.Destructive {
		t.Errorf("idle: %v %v", bg, fg)
	}
	if bg, _ = fa1ErrorSubmit(p, false, true); bg != p.Destructive.Alpha(0.2) {
		t.Errorf("hover: %v", bg)
	}
	if _, fg = fa1ErrorSubmit(p, true, false); fg != p.MutedForeground.Alpha(0.6) {
		t.Errorf("disabled: %v", fg)
	}
}

func TestFa1ChipPress(t *testing.T) {
	fa1ChipPainted("alma://thread/a", ui.Rect{X: 10, Y: 10, W: 50, H: 18}, ui.Hex("#ffffff"), 12, 0)
	fa1ChipPainted("alma://thread/a", ui.Rect{X: 10, Y: 200, W: 50, H: 18}, ui.Hex("#000000"), 14, 1)
	fa1ChipPress("alma://thread/a", 20, 205)
	if lk := fa1ChipDragLook(); !lk.painted || lk.cur != ui.Hex("#000000") {
		t.Errorf("press picked %+v", lk)
	}
	fa1ChipPress("alma://thread/a", 30, 15)
	if lk := fa1ChipDragLook(); lk.cur != ui.Hex("#ffffff") {
		t.Errorf("press picked %+v", lk)
	}
	fa1ChipPress("alma://thread/none", 30, 15)
	if lk := fa1ChipDragLook(); lk.painted {
		t.Errorf("unknown uri picked %+v", lk)
	}
}
