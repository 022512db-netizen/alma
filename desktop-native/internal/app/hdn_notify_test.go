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
	oldUse, oldShow, oldChime := hdnUseSystem, hdnShow, qwNtChime
	defer func() { hdnUseSystem, hdnShow, qwNtChime = oldUse, oldShow, oldChime }()
	rang := make(chan struct{}, 2)
	qwNtChime = func() { rang <- struct{}{} }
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
	// The daemon stays quiet; Alma rings its own chime.
	if got.ID != "x" || got.Group != "g" || !got.Silent {
		t.Fatalf("options: %+v", got)
	}
	select {
	case <-rang:
	case <-time.After(2 * time.Second):
		t.Fatal("no chime")
	}
	click()
	act(hdnCTAAction)
	act("ok")
	if clicks != 2 || okActs != 1 {
		t.Fatalf("clicks %d, actions %d", clicks, okActs)
	}
	// Settings > General > Notification sound off: still silent, no chime.
	mu.Unlock()
	a.settingsTree = map[string]any{"general": map[string]any{"notificationSound": false}}
	a.hdnSystem(n, hdnSpec{ID: "y"})
	<-shown
	mu.Lock()
	if !got.Silent {
		t.Fatalf("options: %+v", got)
	}
	select {
	case <-rang:
		t.Fatal("chimed with the sound off")
	case <-time.After(100 * time.Millisecond):
	}
	hdnUseSystem = func() bool { return false }
	if a.hdnSystem(n, hdnSpec{}) {
		t.Fatal("routed while the card is in use")
	}
}

// TestHdnMacOSByChoice: on macOS the card stays the default; Settings >
// General > Use macOS notifications hands them to Notification Center, and
// one macOS refuses (not allowed in System Settings) shows as the card
// instead of being lost (Discord: royce).
func TestHdnMacOSByChoice(t *testing.T) {
	use, show, goos, chime, speak, newWin, wins := hdnUseSystem, hdnShow, hdnGOOS, qwNtChime, qwNtSpeak, qwNtNewWindow, qwNtWindows
	t.Cleanup(func() {
		hdnUseSystem, hdnShow, hdnGOOS, qwNtChime, qwNtSpeak, qwNtNewWindow, qwNtWindows = use, show, goos, chime, speak, newWin, wins
		qwNt = qwNtManager{}
	})
	hdnUseSystem = func() bool { return false }
	qwNtChime, qwNtSpeak = func() {}, func(*App, string) {}
	qwNtNewWindow = func(mygo.WindowOptions) *mygo.Window { return nil }
	qwNtWindows = func(*App) bool { return true }
	qwNt = qwNtManager{}
	var fail error
	shown := make(chan struct{}, 4)
	hdnShow = func(mygo.NotificationOptions, func(), func(string)) error {
		shown <- struct{}{}
		return fail
	}
	a := New()
	n := qwNtNotification{Title: "Agent finished", Message: "Done"}

	hdnGOOS = "darwin"
	if a.hdnSystem(n, hdnSpec{}) {
		t.Fatal("macOS sent to Notification Center without the switch")
	}
	a.settingsTree = map[string]any{"general": map[string]any{"systemNotifications": true}}
	hdnGOOS = "windows"
	if a.hdnSystem(n, hdnSpec{}) {
		t.Fatal("the macOS switch moved Windows' notifications")
	}
	hdnGOOS = "darwin"
	if !a.hdnSystem(n, hdnSpec{}) {
		t.Fatal("the switch is on but the card was used")
	}
	<-shown
	if c := len(qwNt.visible) + len(qwNt.queue); c != 0 {
		t.Fatalf("shown twice: %d cards", c)
	}

	fail = mygo.ErrNotificationsDenied
	a.qwNtNotify(n)
	<-shown
	deadline := time.Now().Add(2 * time.Second)
	for len(qwNt.visible)+len(qwNt.queue) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if c := len(qwNt.visible) + len(qwNt.queue); c != 1 {
		t.Fatalf("denied by macOS: %d cards, want 1", c)
	}
	select {
	case <-shown:
		t.Fatal("the fallback card went to the system again")
	case <-time.After(50 * time.Millisecond):
	}
}
