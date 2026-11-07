package app

import (
	_ "embed"
	"log"
	"runtime"
	"time"

	"github.com/egoist/mygo"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// The tray (menu bar) icon: createTray in electron/main.ts.

var (
	//go:embed menus_assets/almaTrayTemplate@2x.png
	menusTrayTemplate []byte
	//go:embed menus_assets/almaTray@2x.png
	menusTrayColor []byte
	//go:embed menus_assets/alma.png
	menusIconAlma []byte
	//go:embed menus_assets/alma-alt1.png
	menusIconAlt1 []byte
)

// menusTray shows (createTray) or removes (destroyTray) the icon.
func (a *App) menusTray(show bool) {
	s := &a.menus.sys
	if !show {
		if s.tray != nil {
			s.tray.Destroy()
			s.tray = nil
		}
		return
	}
	if s.tray != nil || !a.menusLive() {
		return
	}
	// A template image on macOS, the two-tone portrait elsewhere.
	icon, template := menusTrayColor, false
	if runtime.GOOS == "darwin" {
		icon, template = menusTrayTemplate, true
	}
	t, err := mygo.NewTray(mygo.TrayOptions{ID: "alma", Icon: icon, IconIsTemplate: template, ToolTip: "Alma"})
	if err != nil {
		log.Printf("[Tray] %v", err)
		return
	}
	s.tray, s.trayMenu = t, ""
	// The double click (and Linux's activation) shows the window.
	t.OnClick(func() { a.update(a.menusShowWindow) })
	a.menusTrayMenu()
}

// menusTrayMenu rebuilds the menu when the recorder's state changed, so
// the labels ("Start recording" / "Stop recording") stay accurate.
func (a *App) menusTrayMenu() {
	s := &a.menus.sys
	if s.tray == nil {
		return
	}
	key := "idle"
	if s.recOn {
		key = "rec"
	}
	if s.recStore {
		key += "+store"
	}
	if key == s.trayMenu {
		return
	}
	s.trayMenu = key
	rec := "Activity Recorder"
	toggle := "Start recording"
	tip := "Alma"
	if s.recOn {
		rec += " • recording"
		toggle = "Stop recording"
		tip = "Alma • recording"
	}
	s.tray.SetToolTip(tip)
	click := func(fn func()) func(*mygo.MenuItem, *mygo.Window) {
		return func(*mygo.MenuItem, *mygo.Window) { a.update(fn) }
	}
	s.tray.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
		{Label: "Show Alma", Click: click(a.menusShowWindow)},
		{Label: "Quick Chat", Click: click(a.qwQcShow)}, // qw_a3.go
		mygo.Separator(),
		{Label: rec, Submenu: []*mygo.MenuItem{
			{Label: toggle, Click: click(a.menusToggleRecording)},
			{Label: "Show recent activity digest", Disabled: !s.recStore, Click: click(a.menusDigest)},
			{Label: "Open recorder settings…", Click: click(func() { a.showSettings("", "") })},
		}},
		mygo.Separator(),
		{Label: "Settings", Click: click(func() { a.showSettings("", "") })},
		mygo.Separator(),
		{Label: "Quit Alma", Click: func(*mygo.MenuItem, *mygo.Window) {
			a.menus.sys.quitting = true // isIntentionalQuit
			lcNoteQuit("tray-menu", nil)
			mygo.App.Quit()
		}},
	}))
}

// menusTrayTicker is the 10s label refresh: the recorder's state from
// the backend.
func (a *App) menusTrayTicker() {
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		a.menusPollRecorder()
		select {
		case <-a.ctx.Done():
			return
		case <-t.C:
		}
	}
}

// menusPollRecorder runs off the UI thread.
func (a *App) menusPollRecorder() {
	got := make(chan *api.Client, 1)
	a.onUI(func() { got <- a.client })
	var cl *api.Client
	select {
	case cl = <-got:
	case <-a.ctx.Done():
		return
	}
	if cl == nil {
		return
	}
	on := false
	if st, err := cl.ActivityRecorderStatus(a.ctx); err == nil {
		on = st.Running
	}
	store := false
	if _, err := cl.PalActivityDigest(a.ctx, 5, 1); err == nil {
		store = true
	}
	a.onUI(func() {
		s := &a.menus.sys
		if s.recOn == on && s.recStore == store {
			return
		}
		s.recOn, s.recStore = on, store
		a.menusTrayMenu()
		a.redrawAll()
	})
}

// menusToggleRecording starts or stops the recorder.
func (a *App) menusToggleRecording() {
	cl, on := a.client, a.menus.sys.recOn
	if cl == nil {
		return
	}
	go func() {
		var err error
		if on {
			err = cl.ActivityRecorderStop(a.ctx)
		} else {
			err = cl.ActivityRecorderStart(a.ctx)
		}
		if err != nil {
			log.Printf("[Tray] toggle recording failed: %v", err)
		}
		a.menusPollRecorder()
	}()
}

// menusDigest shows the last hour's digest in a message box.
func (a *App) menusDigest() {
	cl := a.client
	if cl == nil {
		return
	}
	go func() {
		msg, err := cl.PalActivityDigest(a.ctx, 60, 6)
		if err != nil {
			log.Printf("[Tray] digest failed: %v", err)
			return
		}
		if msg == "" {
			msg = "No recent activity recorded yet."
		}
		_, _ = mygo.Dialog.Message(mygo.MessageOptions{
			Type: mygo.MessageInfo, Title: "Activity Digest", Message: "Recent activity", Detail: msg,
			Buttons: []string{"OK"},
		})
	}()
}
