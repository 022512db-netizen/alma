package app

import (
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func TestHdnOptions(t *testing.T) {
	n := qwNtNotification{Title: "Fix the build", Subtitle: "Tab 1 · api · mac1", Message: "All green.", CTA: "Open",
		Status:  &n1NtStatus{Label: "Finished", Tone: "done"},
		Actions: []qwNtAction{{ID: "ok", Label: "OK"}}}
	spec := hdnSpec{ID: "herdr:h1:p1", Group: "herdr:h1"}
	mac := hdnOptions(n, spec, "darwin")
	if mac.ID != spec.ID || mac.Group != spec.Group || mac.Subtitle != n.Subtitle || mac.Body != "Finished · All green." {
		t.Fatalf("darwin options: %+v", mac)
	}
	if len(mac.Actions) != 2 || mac.Actions[0] != (mygo.NotificationAction{ID: hdnCTAAction, Title: "Open"}) || mac.Actions[1].ID != "ok" {
		t.Fatalf("darwin actions: %+v", mac.Actions)
	}
	lx := hdnOptions(n, spec, "linux")
	// linuxNotificationOptions: title and message; the daemon's "Open" is the click.
	if lx.Subtitle != "" || lx.Body != "All green." || len(lx.Actions) != 1 || lx.Actions[0].ID != "ok" || lx.Group != "herdr:h1" {
		t.Fatalf("linux options: %+v", lx)
	}
}

func TestHdnAlertSpec(t *testing.T) {
	spec := hdnAlertSpec(herdr.Alert{Path: herdr.PaneRoute("remote:ab12", "w1:p2")})
	if spec.ID != "herdr:remote:ab12:w1:p2" || spec.Group != "herdr:remote:ab12" {
		t.Fatalf("spec: %+v", spec)
	}
	if s := hdnAlertSpec(herdr.Alert{Path: "/chat/x"}); s != (hdnSpec{}) {
		t.Fatalf("non-agent path: %+v", s)
	}
}

func TestHdnSystemRoutesClicksAndActions(t *testing.T) {
	oldUse, oldShow := hdnUseSystem, hdnShow
	defer func() { hdnUseSystem, hdnShow = oldUse, oldShow }()
	var mu sync.Mutex
	var got mygo.NotificationOptions
	var click func()
	var act func(string)
	shown := make(chan struct{}, 1)
	hdnUseSystem = func() bool { return true }
	hdnShow = func(o mygo.NotificationOptions, c func(), a func(string)) error {
		mu.Lock()
		got, click, act = o, c, a
		mu.Unlock()
		shown <- struct{}{}
		return nil
	}
	a := &App{}
	var clicks, okActs int
	n := qwNtNotification{Title: "t", Message: "m", CTA: "Open", Actions: []qwNtAction{{ID: "ok", Label: "OK"}},
		OnClick:  func() { clicks++ },
		OnAction: func(id string) { okActs++ }}
	if !a.hdnSystem(n, hdnSpec{ID: "x", Group: "g"}) {
		t.Fatal("not routed to the system")
	}
	select {
	case <-shown:
	case <-time.After(2 * time.Second):
		t.Fatal("not shown")
	}
	mu.Lock()
	defer mu.Unlock()
	if got.ID != "x" || got.Group != "g" {
		t.Fatalf("options: %+v", got)
	}
	click()
	act(hdnCTAAction)
	act("ok")
	if clicks != 2 || okActs != 1 {
		t.Fatalf("clicks %d, actions %d", clicks, okActs)
	}
	hdnUseSystem = func() bool { return false }
	if a.hdnSystem(n, hdnSpec{}) {
		t.Fatal("routed while the card is in use")
	}
}
