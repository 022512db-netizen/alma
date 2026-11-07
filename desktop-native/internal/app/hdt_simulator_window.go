package app

// The simulator popped out (origin herdr/SimulatorWindow.tsx): its own
// frameless, transparent window shaped like the device, a dark rim around
// the screen and a title bar that fades in near the top. Only the name in
// the title bar drags the window, so a swipe on the screen stays a swipe.

import (
	"math"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

const (
	hdtWinTop      = 36
	hdtWinSide     = 8
	hdtWinBottom   = 8
	hdtWinReach    = 28
	hdtWinPopped   = 720
	hdtWinMinEdge  = 160
	hdtWinDefaultW = 402
	hdtWinDefaultH = 874
)

// hdtSimWin is one popped-out simulator.
type hdtSimWin struct {
	win      *mygo.Window
	st       *hdtSimState
	hostID   string
	hostName string
	name     string
	onTop    bool
	shape    [2]int // the device viewport the window was last shaped for
	frameOn  bool
	frameAt  time.Time
	hideSeq  int
	title    string // the OS title last set: SimulatorWindow's document.title
}

// hdtWinSize is the window's content size for a screen of w×h whose long
// edge is long.
func hdtWinSize(w, h, long float64) (int, int) {
	if w <= 0 || h <= 0 {
		w, h = hdtWinDefaultW, hdtWinDefaultH
	}
	var sw, sh float64
	if h >= w {
		sh = long
		sw = long * w / h
	} else {
		sw = long
		sh = long * h / w
	}
	sw, sh = math.Max(sw, hdtWinMinEdge), math.Max(sh, hdtWinMinEdge)
	return int(math.Round(sw)) + 2*hdtWinSide, int(math.Round(sh)) + hdtWinTop + hdtWinBottom
}

// hdtPopOutSimulator opens the pane's simulator udid in its own window.
func (a *App) hdtPopOutSimulator(pane *hdtPane, udid, name string) {
	if a.win == nil || pane.Backend == nil {
		return
	}
	b := pane.Backend
	key := hdtSimKey(b.HostID, udid, true)
	s := a.hdt()
	if old := s.sims[key]; old != nil && old.win != nil {
		old.win.win.Focus()
		return
	}
	st := a.hdtSimFor(b, udid, true)
	sw := &hdtSimWin{st: st, hostID: pane.HostID, hostName: pane.HostName, name: name}
	st.win = sw
	ls := st.live.State()
	cw, ch := hdtWinSize(float64(ls.Width), float64(ls.Height), hdtWinPopped)
	go a.win.Update(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title: name, Width: cw, Height: ch, UseContentSize: true,
			MinWidth: hdtWinMinEdge, MinHeight: hdtWinMinEdge,
			Frameless: true, Transparent: c3HdtSimTransparent, BackgroundColor: c3HdtSimBackground, CornerRadius: 14, // c3_herdr.go: #171717 off macOS
			DisableMaximize: true, DisableFullScreen: true,
			Content: ui.View(func(c *ui.Context) { a.hdtSimWindowView(c, sw) }),
		})
		sw.win = win
		a.gwTrack(win)
		a.hdtSimAspect(sw)
		win.OnClosed(func() {
			a.update(func() {
				st.live.Close()
				if s.sims[key] == st {
					delete(s.sims, key)
				}
			})
		})
	})
}

func (a *App) hdtSimWindowView(c *ui.Context, sw *hdtSimWin) {
	p := a.palette(c)
	st := sw.st
	st.seen = a.hdt().gen
	ls := st.live.State()
	name := ls.Name
	if name == "" {
		name = sw.name
	}
	if sw.win != nil && name != "" && name != sw.title {
		sw.title = name
		go sw.win.SetTitle(name)
	}
	// A rotation or another device: reshape the window, keeping its long edge.
	if ls.Width > 0 && ls.Height > 0 && sw.win != nil {
		vp := [2]int{int(ls.Width), int(ls.Height)}
		if sw.shape != vp {
			first := sw.shape == [2]int{}
			sw.shape = vp
			cw, ch := sw.win.ContentSize()
			long := math.Max(float64(cw-2*hdtWinSide), float64(ch-hdtWinTop-hdtWinBottom))
			if first {
				long = hdtWinPopped
			}
			w, h := hdtWinSize(float64(ls.Width), float64(ls.Height), long)
			win, vw, vh := sw.win, float64(ls.Width), float64(ls.Height)
			go func() {
				hdtSimLockAspect(win, vw, vh)
				if w != cw || h != ch {
					win.SetContentSize(w, h)
				}
			}()
		}
	}
	root := ui.Box(c.Key("hdt-simwin")).Fill().Radius(14).Clip().Background(ui.RGBA(0, 0, 0, 0))
	// The frame shows near the top, on the rim, or while a menu is open.
	px, py, over := root.PointerPosition()
	rb := root.Bounds()
	near := over && (py < hdtWinTop+hdtWinReach || px < hdtWinSide || px > rb.W-hdtWinSide || py > rb.H-hdtWinBottom) // z6: the rim is FRAME's, not the reach
	want := near || st.hwOpen || st.pickOpen
	if want {
		sw.frameOn = true
		sw.hideSeq++
	} else if sw.frameOn {
		sw.hideSeq++
		seq := sw.hideSeq
		delay := 700 * time.Millisecond
		if !over {
			delay = 400 * time.Millisecond
		}
		time.AfterFunc(delay, func() {
			a.update(func() {
				if sw.hideSeq == seq {
					sw.frameOn = false
				}
			})
		})
	}
	frameA := root.AnimateWith("hdt-frame", map[bool]float32{true: 1, false: 0}[sw.frameOn], 150*time.Millisecond, cssEase)
	root.Children(func() {
		// The rim.
		ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Radius(14).Background(ui.RGBA(23, 23, 23, 0.95)).
			InsetShadow(0, 0, 0, 0.5, ui.RGBA(255, 255, 255, 0.14)).Opacity(frameA).PassThrough() // z6: inset 0.5px
		// The title bar.
		bar := ui.Row(c).Absolute().Top(0).Left(0).Right(0).Height(hdtWinTop).Padding(0, 14).Gap(3.25).AlignItems(ui.Center).Opacity(frameA) // z6: gap-1
		if !sw.frameOn {
			bar.PassThrough() // z6: pointer-events-none while the frame is hidden
		}
		bar.Children(func() {
			title := ui.Row(c).Grow(1).MinWidth(0).FillHeight().AlignItems(ui.Center).DragWindow().Children(func() {
				// z6: one truncating span, the host inside it (and font-medium too).
				spans := []ui.Span{{Text: name, Color: ui.RGB(255, 255, 255)}}
				if sw.hostName != "" {
					spans = append(spans, ui.Span{Text: " · " + sw.hostName, Color: ui.RGBA(255, 255, 255, 0.55)})
				}
				ui.RichText(c, spans...).FontSize(12).FontWeight(500).MaxLines(1).Shrink(1).MinWidth(0)
			})
			_ = title
			fg, hoverBg := ui.RGBA(255, 255, 255, 0.8), ui.RGBA(255, 255, 255, 0.15)
			white := ui.RGB(255, 255, 255)
			// z6: the buttons are their own gap-0.5 group.
			ui.Row(c.Key("btns")).Gap(1.625).AlignItems(ui.Center).Shrink(0).Children(func() {
				a.hdtSimBar(c, p, st, name, fg, white, hoverBg)
				// z6: on top is text-white and a filled pin, not a background.
				pinFg, pinIcon := fg, hdtIconPin
				if sw.onTop {
					pinFg, pinIcon = white, z6PinFilled
				}
				pin := z6Title(c, p, hdtGhost(c, pinIcon, 19.5, 11.375, radiusMd, pinFg, white, hoverBg, i18n.T("herdr.simulator.keepOnTop", "Keep on top"), false).Key("pin"), i18n.T("herdr.simulator.keepOnTop", "Keep on top"))
				if pin.Clicked() {
					sw.onTop = !sw.onTop
					on, win := sw.onTop, sw.win
					if win != nil {
						go win.SetAlwaysOnTop(on)
					}
				}
				if z6Title(c, p, hdtGhost(c, hdtIconPanelRightClose, 19.5, 11.375, radiusMd, fg, white, hoverBg, i18n.T("herdr.simulator.dock", "Dock beside the chat"), false).Key("dock"), i18n.T("herdr.simulator.dock", "Dock beside the chat")).Clicked() {
					a.hdtSetDock(&hdtDockPref{Host: sw.hostID, UDID: st.udid, Name: name})
					a.hdtCloseSimWin(sw)
					a.hdtDockLanded()
				}
				if z6Title(c, p, hdtGhost(c, hdtIconX, 19.5, 11.375, radiusMd, fg, white, hoverBg, i18n.T("herdr.simulator.close", "Close"), false).Key("close"), i18n.T("herdr.simulator.close", "Close")).Clicked() {
					a.hdtCloseSimWin(sw)
				}
			})
		})
		// The screen.
		ui.Column(c).Absolute().Top(hdtWinTop).Left(hdtWinSide).Right(hdtWinSide).Bottom(hdtWinBottom).Children(func() {
			a.hdtSimScreen(c, p, st, sw.hostName, name, true)
		})
	})
}

func (a *App) hdtCloseSimWin(sw *hdtSimWin) {
	if w := sw.win; w != nil {
		go w.Close()
	}
}

// hdtSimWinFor is the window state, for tests.
func (a *App) hdtSimWinFor(b *herdr.Backend, udid string) *hdtSimWin {
	if st := a.hdt().sims[hdtSimKey(b.HostID, udid, true)]; st != nil {
		return st.win
	}
	return nil
}
