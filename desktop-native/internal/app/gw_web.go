package app

import (
	"strings"

	"github.com/egoist/mygo"
)

// The web debug / sign-in windows (electron/main.ts webfetch- and
// websearch-open-*-debug-window): a plain web view over the main window's
// bounds, where the user signs in to Google or Xiaohongshu, or watches
// what WebFetch's browser sees.
//
// Electron then copies the default session's cookies into the tool
// partitions when the window closes (syncAllCookiesToToolSessions);
// natively brCkSyncOnClose (br_cookies.go) does.

// gwWebWins keeps one window per purpose: opening it again focuses it.
var gwWebWins = map[string]*mygo.Window{}

func (a *App) gwOpenWebWindow(key, title, u string) {
	if w := gwWebWins[key]; w != nil {
		w.Focus()
		return
	}
	if a.win == nil {
		return
	}
	go a.win.Update(func() {
		if gwWebWins[key] != nil {
			return
		}
		b := a.win.Bounds()
		w := mygo.NewWindow(mygo.WindowOptions{
			Title: title, URL: u,
			X: b.X, Y: b.Y, Width: max(b.Width, 800), Height: max(b.Height, 600),
		})
		gwWebWins[key] = w
		w.OnClosed(func() {
			a.update(func() {
				if gwWebWins[key] == w {
					delete(gwWebWins, key)
				}
				a.brCkSyncOnClose(key) // syncAll/GoogleCookiesToToolSessions (br_cookies.go)
			})
		})
	})
}

// gwOpenWebFetchBrowser is webfetch-open-debug-window(url?).
func (a *App) gwOpenWebFetchBrowser(u string) {
	u = strings.TrimSpace(u)
	if u == "" {
		u = "https://www.google.com/"
	}
	a.gwOpenWebWindow("webfetch", "WebFetch Browser", u)
}

// gwOpenWebSearchGoogle is websearch-open-debug-window.
func (a *App) gwOpenWebSearchGoogle() {
	a.gwOpenWebWindow("google", "WebSearch Debug - Google", "https://www.google.com/")
}

// gwOpenWebSearchXiaohongshu is websearch-open-xiaohongshu-debug-window.
func (a *App) gwOpenWebSearchXiaohongshu() {
	a.gwOpenWebWindow("xiaohongshu", "WebSearch Debug - Xiaohongshu", "https://www.xiaohongshu.com/")
}
