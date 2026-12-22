package app

// A video's full screen button fills the screen (Discord: TheSiren). On
// macOS WKWebView takes the element full screen itself; WebView2 and
// WebKitGTK only fill the web view's own box, so in the chat's player (or
// the side panel's) the button did nothing visible. There the page reports
// its fullscreenchange, and Alma draws that page alone over the whole
// window, black around the picture, and puts the window full screen with
// it, until the page leaves full screen (its button, Esc).

import (
	"runtime"
	"strings"

	"github.com/egoist/mygo/ui"
)

// cvVidFullJS is the page side: full screen in and out, and Esc out.
const cvVidFullJS = `
const cvFull = () => { document.title = 'ap:full:' + (document.fullscreenElement ? 1 : 0) + ':' + Date.now(); };
document.addEventListener('fullscreenchange', cvFull);
document.addEventListener('webkitfullscreenchange', cvFull);
document.addEventListener('keydown', e => { if (e.key === 'Escape' && document.fullscreenElement && document.exitFullscreen) document.exitFullscreen().catch(() => {}); });
`

// cvVidNativeFull: the web view takes an element full screen itself.
var cvVidNativeFull = func() bool { return runtime.GOOS == "darwin" }

// cvVidFullMsg takes a page's "full:" message; false for any other.
func (a *App) cvVidFullMsg(w *apWeb, m string) bool {
	rest, ok := strings.CutPrefix(m, "full:")
	if !ok {
		return false
	}
	if !cvVidNativeFull() {
		a.cvVidSetFull(w, strings.HasPrefix(rest, "1"))
	}
	return true
}

// cvVidSetFull shows w's page over the window, or back where it was. The
// window goes full screen with it, unless it already was: then it stays so.
func (a *App) cvVidSetFull(w *apWeb, on bool) {
	ps := a.apS()
	win := hdtFullWindow(a)
	if on {
		if ps.fullWeb == w {
			return
		}
		if ps.fullWeb == nil {
			ps.fullKept = win != nil && win.IsFullScreen()
		}
		ps.fullWeb = w
		if win != nil && !ps.fullKept {
			win.SetFullScreen(true)
		}
		return
	}
	if ps.fullWeb != w {
		return
	}
	ps.fullWeb = nil
	if win != nil && !ps.fullKept && win.IsFullScreen() {
		win.SetFullScreen(false)
	}
	ps.fullKept = false
}

// cvVidFullscreen draws the full screen page over everything else.
func (a *App) cvVidFullscreen(c *ui.Context) {
	w := a.apS().fullWeb
	if w == nil {
		return
	}
	if w.gone {
		a.cvVidSetFull(w, false)
		return
	}
	black := ui.Hex("#000000")
	ui.Column(c.Key("cv-vid-full")).Absolute().Left(0).Top(0).Right(0).Bottom(0).Background(black).Children(func() {
		w.build(c, black)
	})
}
