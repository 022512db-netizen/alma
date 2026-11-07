package app

import (
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// WebSearchSettings.tsx: the engine Select (Google / Xiaohongshu), the
// Google and Xiaohongshu settings cards with Xiaohongshu's cookie
// export/import/clear, and the WebFetch browser launcher.
//
// The debug windows are gw_web.go's; the cookie buttons are
// br_cookies.go's (native sessions plus the server's tool cookie jar).

func init() {
	settingsPages["websearch"] = (*App).settingsWebSearch
	settingsDefaults["webSearch.engine"] = "google"
}

type webSearchStatus int

const (
	webSearchIdle webSearchStatus = iota
	webSearchSuccess
	webSearchError
)

type webSearchState struct {
	url       string
	urlInit   bool
	status    webSearchStatus
	message   string
	statusGen int
	busy      bool // a cookie action is running (cookieStatus === 'loading')
}

// webSearchShow is showStatus: the message clears after 3s.
func (a *App) webSearchShow(st *webSearchState, status webSearchStatus, msg string) {
	st.status, st.message = status, msg
	st.statusGen++
	gen := st.statusGen
	time.AfterFunc(3*time.Second, func() {
		a.update(func() {
			if st.statusGen == gen {
				st.status, st.message = webSearchIdle, ""
			}
		})
	})
}

func (a *App) settingsWebSearch(c *ui.Context, p *theme.Palette) {
	s := &a.sw
	st := pageState[webSearchState](s, "websearch")
	if !st.urlInit {
		st.url, st.urlInit = "https://", true
	}
	T := i18n.T
	engine := s.str("webSearch.engine")
	if engine == "" {
		engine = "google"
	}
	ui.Column(c).Gap(19.5).Children(func() {
		sCard(c.Key("ws-engine"), p, func() {
			sH3(c, p, T("settings.webSearch.searchEngine", "Search Engine"), 13)
			ui.Column(c).Children(func() {
				sFieldLabel(c, p, T("settings.webSearch.selectEngine", "Select Search Engine"))
				opts := []selOpt{{"google", "Google"}, {"xiaohongshu", T("settings.webSearch.xiaohongshu", "Xiaohongshu (RED)")}}
				if v, ok := s.sSelect(c, p, "webSearch-engine", engine, opts); ok {
					s.set("webSearch.engine", v)
				}
				if engine == "xiaohongshu" {
					ui.Text(c, T("settings.webSearch.xiaohongshuWarning", "")).FontSize(textXs).LineHeight(lhXs).
						TextColor(p.Destructive).Margin(6.5, 0, 0, 0)
				}
				sDesc(c, p, T("settings.webSearch.engineDescription", ""), 0).Margin(6.5, 0, 0, 0)
			})
		})
		sCard(c.Key("ws-google"), p, func() {
			sH3(c, p, T("settings.webSearch.googleSettings", "Google Search Settings"), 13)
			sStack(c, 13, func() {
				webSearchText(c, p, T("settings.webSearch.googleSettingsDesc", ""))
				ui.Row(c).Children(func() {
					if g5Button(c.Key("ws-google-open"), p, g5Btn{v: g5Outline}, T("settings.webSearch.openGoogleSettings", "Open Google Settings")).Clicked() {
						a.gwOpenWebSearchGoogle()
					}
				})
			})
		})
		sCard(c.Key("ws-xhs"), p, func() {
			sH3(c, p, T("settings.webSearch.xiaohongshuSettings", "Xiaohongshu Settings"), 13)
			sStack(c, 13, func() {
				webSearchText(c, p, T("settings.webSearch.xiaohongshuSettingsDesc", ""))
				ui.Row(c).Children(func() {
					if g5Button(c.Key("ws-xhs-open"), p, g5Btn{v: g5Outline}, T("settings.webSearch.openXiaohongshuSettings", "Open Xiaohongshu Settings")).Clicked() {
						a.gwOpenWebSearchXiaohongshu()
					}
				})
				// border-t pt-4 mt-4 (its mt-4 adds to space-y-4's 13).
				ui.Column(c).Margin(13, 0, 0, 0).Padding(13, 0, 0, 0).Border(1, p.Border).BorderWidth(1, 0, 0, 0).Children(func() {
					ui.Text(c, T("settings.webSearch.cookieManagement", "Cookie Management")).FontSize(textSm).FontWeight(500).
						LineHeight(lhSm).TextColor(p.Foreground).Margin(0, 0, 6.5, 0)
					sDesc(c, p, T("settings.webSearch.cookieManagementDesc", ""), 9.75)
					ui.Row(c).Wrap().Gap(6.5).Children(func() {
						btn := func(key string, v g5Variant, icon *ui.SVG, label string) bool {
							return g5Button(c.Key(key), p, g5Btn{v: v, sm: true, icon: icon, iconGap: 4.875, disabled: st.busy}, label).Clicked() && !st.busy
						}
						if btn("ws-export", g5Outline, siWebSearchDownload, T("settings.webSearch.exportCookies", "Export")) {
							a.brCkExport(st)
						}
						if btn("ws-import", g5Outline, siWebSearchUpload, T("settings.webSearch.importCookies", "Import")) {
							a.brCkImport(st, c.ReadClipboard())
						}
						if btn("ws-clear", g5DestructiveOutline, siWebSearchTrash2, T("settings.webSearch.clearCookies", "Clear")) {
							a.brCkClear(st)
						}
					})
					if st.message != "" {
						fg := p.Foreground
						icon := (*ui.SVG)(nil)
						switch st.status {
						case webSearchSuccess:
							fg, icon = g5Green600, siWebSearchCircleCheck
							if p.Dark {
								fg = g5Green400
							}
						case webSearchError:
							fg, icon = ui.Hex("#e7000b"), siWebSearchCircleAlert
							if p.Dark {
								fg = ui.Hex("#ff6467")
							}
						}
						ui.Row(c).Gap(6.5).AlignItems(ui.Center).Margin(9.75, 0, 0, 0).Children(func() {
							if icon != nil {
								ui.Icon(c, icon).Size(13, 13).TextColor(fg).Shrink(0)
							}
							ui.Text(c, st.message).FontSize(textSm).LineHeight(lhSm).TextColor(fg)
						})
					}
				})
			})
		})
		sCard(c.Key("ws-fetch"), p, func() {
			sH3(c, p, T("settings.webSearch.webFetchBrowser", "WebFetch Browser"), 13)
			sStack(c, 13, func() {
				webSearchText(c, p, T("settings.webSearch.webFetchBrowserDesc", ""))
				ui.Row(c).Gap(6.5).Children(func() {
					in := g5Input(c.Key("ws-url"), p, &st.url, "https://example.com").Grow(1)
					open := in.Submitted()
					if g5Button(c.Key("ws-url-open"), p, g5Btn{v: g5Outline}, T("settings.webSearch.openWebFetchBrowser", "Open Browser")).Clicked() {
						open = true
					}
					if open {
						// window.webFetch.openBrowser(url): the sign-in window.
						a.gwOpenWebFetchBrowser(st.url)
					}
				})
			})
		})
	})
}

// webSearchText is p text-sm text-muted-foreground.
func webSearchText(c *ui.Context, p *theme.Palette, s string) ui.Element {
	return ui.Text(c, s).FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground)
}
