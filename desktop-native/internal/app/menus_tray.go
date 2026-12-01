package app

import (
	_ "embed"
	"log"
	"runtime"
	"time"

	"github.com/egoist/mygo"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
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
	// The template image on macOS and Windows, the two-tone portrait on
	// Linux. Windows draws a template white on a dark taskbar and follows
	// the taskbar when it changes; the two-tone portrait was black line art
	// that Windows 11's dark taskbar swallowed down to a speck of face
	// (X, 2026-12-01: "the taskbar and tray icons are small").
	icon, template := menusTrayColor, false
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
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
	// The language is part of the key: a switch in Settings rebuilds the
	// menu in the new language.
	key += "+" + i18n.Language()
	if key == s.trayMenu {
		return
	}
	s.trayMenu = key
	rec := i18n.T("tray.activityRecorder", "Activity Recorder")
	toggle := i18n.T("tray.startRecording", "Start recording")
	tip := "Alma"
	if s.recOn {
		recording := i18n.T("tray.recording", "recording")
		rec += " • " + recording
		toggle = i18n.T("tray.stopRecording", "Stop recording")
		tip = "Alma • " + recording
	}
	s.tray.SetToolTip(tip)
	s.tray.SetMenu(mygo.NewMenu(a.menusTrayItems(rec, toggle)))
}

// menusTrayItems is the tray's menu, in the current language.
func (a *App) menusTrayItems(rec, toggle string) []*mygo.MenuItem {
	s := &a.menus.sys
	click := func(fn func()) func(*mygo.MenuItem, *mygo.Window) {
		return func(*mygo.MenuItem, *mygo.Window) { a.update(fn) }
	}
	return []*mygo.MenuItem{
		{Label: i18n.T("tray.showApp", "Show Alma"), Click: click(a.menusShowWindow)},
		{Label: i18n.T("tray.quickChat", "Quick Chat"), Click: click(a.qwQcShow)}, // qw_a3.go
		mygo.Separator(),
		{Label: rec, Submenu: []*mygo.MenuItem{
			{Label: toggle, Click: click(a.menusToggleRecording)},
			{Label: i18n.T("tray.showDigest", "Show recent activity digest"), Disabled: !s.recStore, Click: click(a.menusDigest)},
			{Label: i18n.T("tray.recorderSettings", "Open recorder settings…"), Click: click(func() { a.showSettings("", "") })},
		}},
		mygo.Separator(),
		{Label: i18n.T("tray.settings", "Settings"), Click: click(func() { a.showSettings("", "") })},
		mygo.Separator(),
		{Label: i18n.T("tray.quit", "Quit Alma"), Click: func(*mygo.MenuItem, *mygo.Window) {
			a.menus.sys.quitting = true // isIntentionalQuit
			lcNoteQuit("tray-menu", nil)
			mygo.App.Quit()
		}},
	}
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
