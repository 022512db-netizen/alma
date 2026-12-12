package app

import (
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// FeishuSettings.tsx (飞书 / Lark, one component, brand-keyed) and
// WeixinSettings.tsx: the QR-connect bot cards, the bridge status card
// and their workspace bindings.

var chYellow = ui.Hex("#c7b48b") // text-yellow-500
var chRed = ui.Hex("#b37c77")    // bg-red-500 (oklch 0.637 0.237 25.331)

// chPoll is a refreshInterval / setInterval: due once its interval has
// passed since the last fetch, waking the frame loop for the next one.
type chPoll struct {
	at   time.Time
	busy bool
}

func (pl *chPoll) due(c *ui.Context, d time.Duration) bool {
	if pl.busy {
		return false
	}
	if !pl.at.IsZero() {
		if left := d - c.Now().Sub(pl.at); left > 0 {
			c.After(left)
			return false
		}
	}
	return true
}

// chQR decodes a data: URL (or bare base64 PNG) once.
type chQR struct {
	src string
	img ui.ImageSource
}

func (q *chQR) image(src string) ui.ImageSource {
	if src == q.src {
		return q.img
	}
	q.src, q.img = src, nil
	data := src
	if i := strings.Index(data, ","); strings.HasPrefix(data, "data:") && i >= 0 {
		data = data[i+1:]
	}
	if b, err := base64.StdEncoding.DecodeString(data); err == nil {
		if img, err := ui.DecodeImage(b); err == nil {
			q.img = img
		}
	}
	return q.img
}

func chShowInFolder(path string) {
	if path == "" || !mygo.App.IsReady() {
		return
	}
	mygo.Shell.ShowItemInFolder(path)
}

// chInnerCard is a card inside a card (Card className="p-4 bg-muted/30"):
// the grid's padding, over the muted wash.
func chInnerCard(c *ui.Context, p *theme.Palette, fn func()) ui.Element {
	return sgCardBox(c, p).Background(p.Muted.Alpha(0.3)).Padding(sgPadY(), sgCardPadX).Children(fn)
}

// chDot is span.inline-block.h-2.w-2.rounded-full.
func chDot(c *ui.Context, col ui.Color) {
	ui.Box(c).Size(6.5, 6.5).Shrink(0).Radius(3.25).Background(col)
}

// chXsButton is a small secondary button with a leading icon (mgBtn).
func chXsButton(c *ui.Context, p *theme.Palette, icon *ui.SVG, label string, disabled bool) ui.Element {
	return mgBtn(c, p, btnOpt{V: btnOutline, Sm: true, Icon: icon, Label: label, Disabled: disabled}).Shrink(0)
}

// chDangerXs is the small danger text button with a leading icon (mgBtn).
func chDangerXs(c *ui.Context, p *theme.Palette, icon *ui.SVG, label string, disabled bool) ui.Element {
	return mgBtn(c, p, btnOpt{V: btnDanger, Sm: true, Icon: icon, Label: label, Disabled: disabled}).Shrink(0)
}

// chLocale is toLocaleString / toLocaleTimeString in en-US.
func chLocale(ms int64, timeOnly bool) string {
	t := time.UnixMilli(ms)
	if timeOnly {
		return fxSysTimeSec(t) // system locale (fx_sysdates.go)
	}
	return fxSysDateTime(t)
}

// chAgo is formatTimeAgo; weixin passes its i18n keys, Feishu its
// English literals.
func chAgo(ms int64, i18nKeys bool) string {
	sec := int(time.Since(time.UnixMilli(ms)).Seconds())
	if sec < 0 {
		sec = 0
	}
	m, h := sec/60, sec/3600
	d := h / 24
	if !i18nKeys {
		switch {
		case sec < 60:
			return fmt.Sprintf("%ds ago", sec)
		case m < 60:
			return fmt.Sprintf("%dm ago", m)
		case h < 24:
			return fmt.Sprintf("%dh %dm ago", h, m%60)
		}
		return fmt.Sprintf("%dd %dh ago", d, h%24)
	}
	T := i18n.T
	switch {
	case sec < 60:
		return T("settings.weixin.secondsAgo", "{{seconds}}s ago", "seconds", fmt.Sprint(sec))
	case m < 60:
		return T("settings.weixin.minutesAgo", "{{minutes}}m ago", "minutes", fmt.Sprint(m))
	case h < 24:
		return T("settings.weixin.hoursMinutesAgo", "{{hours}}h {{minutes}}m ago", "hours", fmt.Sprint(h), "minutes", fmt.Sprint(m%60))
	}
	return T("settings.weixin.daysHoursAgo", "{{days}}d {{hours}}h ago", "days", fmt.Sprint(d), "hours", fmt.Sprint(h%24))
}

type chStatusText struct {
	title, connection, running, stopped, started, lastEvent, noEvents, debugLogs, botLog, bridgeLog string
	i18nAgo                                                                                         bool
}

// chStatusCard is the Bot Status card both bridges share.
func chStatusCard(c *ui.Context, p *theme.Palette, s *api.CHBridgeStatus, tx chStatusText) {
	row := func(label string, fn func()) {
		ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.Center).Children(func() {
			sLabel(c, p, label).TextColor(p.MutedForeground)
			fn()
		})
	}
	chCard(c, p, sgStackY, func() {
		chHeader(c, p, siChActivity, 20, sgInlineX, tx.title, 0)
		ui.Column(c).Gap(sgCardListGap).Children(func() {
			row(tx.connection, func() {
				ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).Children(func() {
					col, label := chRed, tx.stopped
					if s.Running {
						col, label = chGreen, tx.running
					}
					chDot(c, col)
					ui.Text(c, label).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground)
				})
			})
			if s.StartedAt != nil && *s.StartedAt != 0 {
				row(tx.started, func() {
					ui.Text(c, chLocale(*s.StartedAt, false)).Font(theme.FontMono).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground)
				})
			}
			row(tx.lastEvent, func() {
				text, fg := tx.noEvents, p.Foreground
				if s.LastEventTime != nil && *s.LastEventTime != 0 {
					t := *s.LastEventTime
					text = chLocale(t, true) + " (" + chAgo(t, tx.i18nAgo) + ")"
					if time.Since(time.UnixMilli(t)) > 30*time.Minute {
						fg = chYellow
					}
				}
				ui.Text(c, text).Font(theme.FontMono).FontSize(textSm).LineHeight(lhSm).TextColor(fg)
			})
			ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(p.Border).Padding(sgIconX, 0, 0, 0).Children(func() {
				sLabel(c, p, tx.debugLogs).TextColor(p.MutedForeground)
				ui.Row(c).Gap(sgIconX).Children(func() {
					if chXsButton(c.Key("botlog"), p, siChFolderOpen, tx.botLog, s.LogFile == "").Clicked() {
						chShowInFolder(s.LogFile)
					}
					if chXsButton(c.Key("bridgelog"), p, siChFolderOpen, tx.bridgeLog, s.BridgeLogFile == "").Clicked() {
						chShowInFolder(s.BridgeLogFile)
					}
				})
			})
		})
	})
}

// ---- 飞书 / Lark ----

type chFeishuState struct {
	conn          *api.CHFeishuConnect
	status        *api.CHBridgeStatus
	connecting    bool
	disconnecting bool
	connPoll      chPoll
	statusPoll    chPoll
	qr            chQR
}

func (st *chState) feishu(brand string) *chFeishuState {
	if st.fs == nil {
		st.fs = map[string]*chFeishuState{}
	}
	if st.fs[brand] == nil {
		st.fs[brand] = &chFeishuState{}
	}
	return st.fs[brand]
}

func (a *App) chFeishuFetchConn(fs *chFeishuState, brand string) {
	client := a.client
	if client == nil {
		return
	}
	fs.connPoll.busy = true
	go func() {
		r, err := client.CHFeishuState(a.ctx, brand)
		a.update(func() {
			fs.connPoll.busy, fs.connPoll.at = false, time.Now()
			if err == nil {
				fs.conn = r
			}
		})
	}()
}

func (a *App) chFeishuFetchStatus(fs *chFeishuState, brand string) {
	client := a.client
	if client == nil {
		return
	}
	fs.statusPoll.busy = true
	go func() {
		r, err := client.CHFeishuStatus(a.ctx, brand)
		a.update(func() {
			fs.statusPoll.busy, fs.statusPoll.at = false, time.Now()
			fs.status = r
			if err != nil {
				fs.status = nil
			}
		})
	}()
}

func (a *App) chFeishu(c *ui.Context, p *theme.Palette, st *chState, brand string) {
	s := &a.sw
	fs := st.feishu(brand)
	isLark := brand == "lark"
	// Its own words in the UI language (Discord: humorce); the brand is a name.
	q := func(key, fallback string, args ...any) string {
		return i18n.T("settings.feishuQr."+key, fallback, args...)
	}
	brandName, region := q("brandFeishu", "Feishu"), q("brandFeishu", "Feishu")
	if isLark {
		brandName, region = "Lark", q("regionLark", "Lark (international)")
	}
	on := s.on(brand + ".enabled")
	phase := "idle"
	if fs.conn != nil && fs.conn.Phase != "" {
		phase = fs.conn.Phase
	}
	connected := phase == "connected"
	inFlight := phase == "installing" || phase == "pending_scan" || phase == "finalizing"
	if on && a.client != nil {
		d := 15 * time.Second
		if inFlight {
			d = 2 * time.Second
		}
		if fs.connPoll.due(c, d) {
			a.chFeishuFetchConn(fs, brand)
		}
		if connected && fs.statusPoll.due(c, 5*time.Second) {
			a.chFeishuFetchStatus(fs, brand)
		}
	}
	if !on || !connected {
		fs.status = nil
	}
	if !on {
		fs.connPoll.at = time.Time{}
	}
	hints := map[string]string{
		"installing":   q("installing", "Preparing the {{brand}} CLI…", "brand", brandName),
		"pending_scan": q("pendingScan", "Open the {{brand}} app on your phone, scan the QR code and confirm", "brand", brandName),
		"finalizing":   q("finalizing", "Finishing the connection…"),
	}
	cancel := func() {
		client := a.client
		if client == nil {
			return
		}
		go func() {
			_ = client.CHFeishuCancel(a.ctx, brand)
			a.update(func() { a.chFeishuFetchConn(fs, brand) })
		}()
	}
	sStack(c, sgCardGap, func() {
		chCard(c.Key("fs-bot"), p, sgStackY, func() {
			chBrandHeader(c, p, chBrandFeishu, 20, sgInlineX, q("bot", "{{brand}} Bot", "brand", brandName))
			ui.Column(c).Gap(sgStackY).Children(func() {
				if chSwitchRow(c, p, q("enableBot", "Enable {{brand}} Bot", "brand", brandName), q("enableBotDescription", "Connect Alma to {{region}} for messaging", "region", region), on, nil) {
					chUpdate(s, brand, "enabled", !on)
				}
				if !on {
					return
				}
				chInnerCard(c.Key("fs-conn-"+phase), p, func() {
					switch {
					case connected:
						a.chFeishuConnected(c, p, fs, brand, brandName, region)
					case phase == "pending_scan" && fs.conn.QRDataURL != "":
						ui.Column(c).Gap(sgCardListGap).AlignItems(ui.Center).Children(func() {
							img := ui.Box(c).Size(169, 169).Radius(7.375).Border(1, p.Border).Background(ui.Hex("#ffffff")).Clip()
							img.Children(func() {
								if src := fs.qr.image(fs.conn.QRDataURL); src != nil {
									ui.Image(c, src).Size(167, 167).Label(q("qrAlt", "{{brand}} QR code", "brand", brandName))
								}
							})
							if fs.conn.ScanPurpose == "user" {
								ui.RichText(c).FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground).TextAlign(ui.Center).Children(func() {
									ui.Text(c, q("scanAgain", "Scan once more")).FontWeight(500).TextColor(p.Foreground)
									ui.Text(c, q("scanAgainDetail", " to authorize {{brand}} Docs / Drive (step two)", "brand", brandName))
								})
							} else {
								ui.Text(c, hints["pending_scan"]).FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground).TextAlign(ui.Center)
							}
							ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).Children(func() {
								g2Spinner(c, img, 9.75, p.MutedForeground)
								ui.Text(c, q("waitingForScan", "Waiting for the scan to be confirmed…")).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
							})
							if chXsButton(c.Key("cancel"), p, nil, i18n.T("common.cancel", "Cancel"), false).Clicked() {
								cancel()
							}
						})
					case inFlight:
						ui.Column(c).Gap(sgCardListGap).AlignItems(ui.Center).Padding(sgStackY, 0).Children(func() {
							box := ui.Box(c).Size(20, 20)
							box.Children(func() { g2Spinner(c, box, 20, p.MutedForeground) })
							hint := hints[phase]
							if hint == "" {
								hint = q("working", "Working…")
							}
							ui.Text(c, hint).FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground)
							if chXsButton(c.Key("cancel"), p, nil, i18n.T("common.cancel", "Cancel"), false).Clicked() {
								cancel()
							}
						})
					default:
						ui.Column(c).Gap(sgCardListGap).AlignItems(ui.Center).Padding(sgIconX, 0).Children(func() {
							ui.Text(c, q("intro", "Scan one QR code to connect, with no app to create and no keys to fill in")).FontSize(textSm).LineHeight(lhSm).
								TextColor(p.MutedForeground).TextAlign(ui.Center)
							if phase == "error" && fs.conn != nil && fs.conn.Error != "" {
								ui.Text(c, fs.conn.Error).FontSize(textXs).LineHeight(lhXs).TextColor(p.Destructive).TextAlign(ui.Center).MaxWidth(661)
							}
							icon, label := siChQrCode, q("connect", "Scan to Connect")
							if phase == "error" {
								icon, label = siChRefreshCw, q("regenerate", "Generate a New QR Code")
							}
							if wsButton(c.Key("start"), p, btnPrimary, icon, sgTight, label, 26, fs.connecting, fs.connecting).Clicked() && !fs.connecting {
								a.chFeishuStart(fs, brand)
							}
						})
					}
				})
				a.chModelField(c.Key("fs-model"), p, st, brand, i18n.T("settings.weixin.defaultModel", "Default Model"), q("defaultModelDescription", "AI model for {{brand}} conversations. Falls back to the global default if not set.", "brand", brandName), i18n.T("settings.weixin.selectModelPlaceholder", "Select model..."))
				// A group @ answered in a topic of its own (Discord: closedai777).
				if thr := s.on(brand + ".replyInThread"); chSwitchRow(c, p, q("replyInThread", "Reply in Topics in Groups"), q("replyInThreadDescription", "When the bot is @-mentioned in a group it replies in a topic; each topic is its own conversation"), thr, nil) {
					chUpdate(s, brand, "replyInThread", !thr)
				}
				// Only the listed users' direct messages and the listed groups are answered (Discord: closedai777).
				if wl := s.on(brand + ".allowlistOnly"); chSwitchRow(c, p, q("allowlistOnly", "Only Answer the Allowlist"), q("allowlistOnlyDescription", "Only direct messages from allowlisted users and allowlisted groups get a reply"), wl, nil) {
					chUpdate(s, brand, "allowlistOnly", !wl)
				}
				if s.on(brand + ".allowlistOnly") {
					a.chIDList(c, p, st, brand, "allowedUserIds", nil, q("userAllowlist", "Direct Message Allowlist"), "", q("userIdPlaceholder", "Open ID, e.g. ou_xxxxx"), nil)
					a.chIDList(c, p, st, brand, "allowedChatIds", nil, q("chatAllowlist", "Group Allowlist"), "", q("chatIdPlaceholder", "Chat ID, e.g. oc_xxxxx"), nil)
				}
				// Groups where every message is answered, @ or not (Discord: immaculate_moose_46947).
				a.chIDList(c, p, st, brand, "noMentionChatIds", nil, q("noMentionChats", "Groups Answered Without @"), q("noMentionChatsHint", "Every message in these groups gets a reply; other groups still need the bot @-mentioned"), q("chatIdPlaceholder", "Chat ID, e.g. oc_xxxxx"), nil)
				otherRegion := q("regionLark", "Lark (international)")
				if isLark {
					otherRegion = q("regionFeishu", "Feishu (China)")
				}
				other := q("independent", "Independent of the {{other}} connection; both can be used at once.", "other", otherRegion)
				ui.Column(c).Gap(sgIconX).Children(func() {
					chIconLabel(c, p, siChGlobe, 16, q("mode", "Connection Mode"))
					sDesc(c, p, q("modeDescription", "A WebSocket connection through the official {{brand}} CLI (lark-cli) that creates the app and manages credentials for you; no public IP or tunnelling tool needed. {{independent}}", "brand", brandName, "independent", other), 0)
				})
			})
		})
		if !on {
			return
		}
		if connected && fs.status != nil {
			chStatusCard(c.Key("fs-status"), p, fs.status, chStatusText{
				title: q("status", "Status"), connection: q("connectionStatus", "Connection Status"),
				running: i18n.T("settings.weixin.running", "Running"), stopped: i18n.T("settings.weixin.stopped", "Stopped"), started: q("startedAt", "Started"),
				lastEvent: q("lastEvent", "Last Event"), noEvents: i18n.T("settings.weixin.noEventsYet", "No events yet"), debugLogs: i18n.T("settings.weixin.debugLogs", "Debug Logs"),
				botLog: q("botLog", "Bot Log"), bridgeLog: q("bridgeLog", "Bridge Log"), i18nAgo: true,
			})
		}
		a.chBindings(c.Key("fs-bind"), p, st, brand, "Chat ID", "e.g. oc_xxxxx")
	})
}

func (a *App) chFeishuConnected(c *ui.Context, p *theme.Palette, fs *chFeishuState, brand, brandName, region string) {
	appID := ""
	if info := fs.conn.AppInfo; info != nil {
		if v, ok := info["appId"].(string); ok && v != "" {
			appID = v
		} else if v, ok := info["app_id"].(string); ok && v != "" {
			appID = v
		} else if app, ok := info["app"].(map[string]any); ok {
			appID, _ = app["app_id"].(string)
		}
	}
	q := func(key, fallback string, args ...any) string {
		return i18n.T("settings.feishuQr."+key, fallback, args...)
	}
	line := q("connectedVia", "Connected through the {{brand}} CLI", "brand", brandName)
	if appID != "" {
		line = "App: " + appID
	}
	if fs.conn.CLIVersion != "" {
		line += " · lark-cli v" + fs.conn.CLIVersion
	}
	ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.Center).Gap(sgCardListGap).Children(func() {
		ui.Column(c).MinWidth(0).Shrink(1).Children(func() {
			ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).Children(func() {
				chDot(c, chGreen)
				ui.Text(c, q("connectedRegion", "Connected · {{region}}", "region", region)).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground)
			})
			ui.Text(c, line).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).Margin(sgTextY, 0, 0, 0).MaxLines(1).Ellipsis("…")
		})
		label := q("disconnect", "Disconnect")
		if fs.disconnecting {
			label = q("disconnecting", "Disconnecting…")
		}
		if chDangerXs(c.Key("disconnect"), p, siChUnlink, label, fs.disconnecting).Clicked() && !fs.disconnecting {
			client := a.client
			if client == nil {
				return
			}
			fs.disconnecting = true
			go func() {
				_ = client.CHFeishuDisconnect(a.ctx, brand)
				a.update(func() {
					fs.disconnecting, fs.status = false, nil
					a.chFeishuFetchConn(fs, brand)
				})
			}()
		}
	})
}

func (a *App) chFeishuStart(fs *chFeishuState, brand string) {
	client := a.client
	if client == nil {
		return
	}
	fs.connecting = true
	go func() {
		r, err := client.CHFeishuStart(a.ctx, brand)
		a.update(func() {
			fs.connecting = false
			if err == nil && r != nil {
				fs.conn = r
				fs.connPoll.at = time.Now()
			}
		})
	}()
}

// ---- WeChat ----

type chWeixinState struct {
	status     *api.CHBridgeStatus
	qrCode     *api.CHWeixinQR
	qrLoading  bool
	loggingOut bool
	statusPoll chPoll
	qrPoll     chPoll
	qr         chQR
}

func (a *App) chWeixinFetchStatus(wx *chWeixinState) {
	client := a.client
	if client == nil {
		return
	}
	wx.statusPoll.busy = true
	go func() {
		r, err := client.CHWeixinStatus(a.ctx)
		a.update(func() {
			wx.statusPoll.busy, wx.statusPoll.at = false, time.Now()
			wx.status = r
			if err != nil {
				wx.status = nil
			}
		})
	}()
}

func (a *App) chWeixinFetchQR(wx *chWeixinState, loading bool) {
	client := a.client
	if client == nil {
		return
	}
	if loading {
		wx.qrLoading = true
	}
	wx.qrPoll.busy = true
	go func() {
		r, err := client.CHWeixinQRCode(a.ctx)
		a.update(func() {
			wx.qrPoll.busy, wx.qrPoll.at = false, time.Now()
			if loading {
				wx.qrLoading = false
			}
			switch {
			case err == nil:
				wx.qrCode = r
				if r.LoggedIn {
					a.chWeixinFetchStatus(wx)
				}
			case loading:
				wx.qrCode = nil
			}
		})
	}()
}

func (a *App) chWeixin(c *ui.Context, p *theme.Palette, st *chState) {
	s := &a.sw
	T := i18n.T
	wx := &st.wx
	on := s.on("weixin.enabled")
	if on && a.client != nil {
		if wx.statusPoll.due(c, 5*time.Second) {
			a.chWeixinFetchStatus(wx)
		}
		if q := wx.qrCode; q != nil && !q.LoggedIn && !q.Expired && wx.qrPoll.due(c, 3*time.Second) {
			a.chWeixinFetchQR(wx, false)
		}
	}
	if !on {
		wx.status, wx.statusPoll.at = nil, time.Time{}
	}
	loggedIn := (wx.status != nil && wx.status.LoggedIn) || (wx.qrCode != nil && wx.qrCode.LoggedIn)
	sStack(c, sgCardGap, func() {
		chCard(c.Key("wx-bot"), p, sgStackY, func() {
			chBrandHeader(c, p, chBrandWeChat, 20, sgInlineX, "WeChat")
			ui.Column(c).Gap(sgStackY).Children(func() {
				if chSwitchRow(c, p, T("settings.weixin.enableBot", "Enable WeChat Bot"), T("settings.weixin.enableBotDescription", ""), on, nil) {
					chUpdate(s, "weixin", "enabled", !on)
				}
				if !on {
					return
				}
				chInnerCard(c.Key(fmt.Sprint("wx-login-", loggedIn)), p, func() {
					if loggedIn {
						ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.Center).Children(func() {
							ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).Children(func() {
								chDot(c, chGreen)
								ui.Text(c, T("settings.weixin.loggedIn", "Logged in")).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground)
							})
							label := T("settings.weixin.logout", "Log out")
							if wx.loggingOut {
								label = T("settings.weixin.loggingOut", "Logging out...")
							}
							if chDangerXs(c.Key("logout"), p, siChLogOut, label, wx.loggingOut).Clicked() && !wx.loggingOut {
								a.chWeixinLogout(wx)
							}
						})
						return
					}
					ui.Column(c).Gap(sgCardListGap).AlignItems(ui.Center).Children(func() {
						ui.Text(c, T("settings.weixin.scanQrHint", "Scan QR code with WeChat to log in")).FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground)
						q := wx.qrCode
						refresh := func(label string) {
							b := wsButton(c.Key("qr-refresh"), p, btnOutline, siChRefreshCw, sgTight, label, 26, wx.qrLoading, false)
							if b.Clicked() && !wx.qrLoading {
								a.chWeixinFetchQR(wx, true)
							}
						}
						switch {
						case q != nil && q.QRCode != "":
							ui.Column(c).Gap(sgIconX).AlignItems(ui.Center).Children(func() {
								src := q.QRCode
								if !strings.HasPrefix(src, "data:") {
									src = "data:image/png;base64," + src
								}
								ui.Box(c).Size(156, 156).Radius(7.375).Border(1, p.Border).Clip().Children(func() {
									if img := wx.qr.image(src); img != nil {
										ui.Image(c, img).Size(154, 154).Label(T("settings.weixin.qrCodeAlt", "WeChat QR code"))
									}
								})
								sDesc(c, p, T("settings.weixin.waitingForScan", "Waiting for scan..."), 0)
							})
						case q != nil && q.Expired:
							ui.Column(c).Gap(sgIconX).AlignItems(ui.Center).Children(func() {
								ui.Text(c, T("settings.weixin.qrExpired", "QR code expired")).FontSize(textSm).LineHeight(lhSm).TextColor(chYellow)
								refresh(T("settings.weixin.refresh", "Refresh"))
							})
						case q != nil && !q.LoggedIn:
							ui.Column(c).Gap(sgIconX).AlignItems(ui.Center).Children(func() {
								ui.Text(c, T("settings.weixin.generatingQr", "Generating QR code...")).FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground)
								label := T("settings.weixin.retry", "Retry")
								if wx.qrLoading {
									label = T("settings.weixin.loading", "Loading...")
								}
								refresh(label)
							})
						default:
							label := T("settings.weixin.showQrCode", "Show QR Code")
							if wx.qrLoading {
								label = T("settings.weixin.loading", "Loading...")
							}
							if sButton(c.Key("show-qr"), p, btnOutlineSm, label, wx.qrLoading).Clicked() && !wx.qrLoading {
								a.chWeixinFetchQR(wx, true)
							}
						}
					})
				})
				a.chModelField(c.Key("wx-model"), p, st, "weixin", T("settings.weixin.defaultModel", "Default Model"),
					T("settings.weixin.defaultModelDescription", ""), T("settings.weixin.selectModelPlaceholder", "Select model..."))
			})
		})
		if !on {
			return
		}
		if wx.status != nil {
			k := func(key, fb string) string { return T("settings.weixin."+key, fb) }
			chStatusCard(c.Key("wx-status"), p, wx.status, chStatusText{
				title: k("status", "Status"), connection: k("connection", "Connection"), running: k("running", "Running"),
				stopped: k("stopped", "Stopped"), started: k("started", "Started"), lastEvent: k("lastEvent", "Last Event"),
				noEvents: k("noEventsYet", "No events yet"), debugLogs: k("debugLogs", "Debug Logs"), botLog: k("botLog", "Bot Log"),
				bridgeLog: k("bridgeLog", "Bridge Log"), i18nAgo: true,
			})
		}
		a.chBindings(c.Key("wx-bind"), p, st, "weixin", T("settings.weixin.conversationId", "Conversation ID"),
			T("settings.weixin.conversationIdPlaceholder", ""))
	})
}

func (a *App) chWeixinLogout(wx *chWeixinState) {
	client := a.client
	if client == nil {
		return
	}
	wx.loggingOut = true
	go func() {
		_ = client.CHWeixinLogout(a.ctx)
		a.update(func() {
			wx.loggingOut, wx.qrCode = false, nil
			a.chWeixinFetchStatus(wx)
		})
	}()
}

// chFeishuBlocked is the senders (allowedUserIds) or groups (allowedChatIds)
// the allowlist turned away lately, each a chip that adds it to the list.
func (a *App) chFeishuBlocked(c *ui.Context, p *theme.Palette, st *chState, brand, key string, ids []string) {
	fs := st.feishu(brand)
	if fs.status == nil {
		return
	}
	a.chBlockedChips(c, p, brand, key, ids, fs.status.Blocked)
}

// chBlockedChips is a bridge's blocked list for one allowlist (key), each
// chip adding its id to section.key.
func (a *App) chBlockedChips(c *ui.Context, p *theme.Palette, section, key string, ids []string, blocked []api.CHBlocked) {
	kind := "user"
	if key == "allowedChatIds" {
		kind = "group"
	}
	has := func(id string) bool {
		for _, e := range ids {
			if e == id {
				return true
			}
		}
		return false
	}
	var rows []api.CHBlocked
	for _, b := range blocked {
		if b.Kind == kind && b.ID != "" && !has(b.ID) {
			rows = append(rows, b)
		}
	}
	if len(rows) == 0 {
		return
	}
	ui.Column(c.Key("blocked-"+key)).Gap(sgTextY).Margin(sgIconX, 0, 0, 0).Children(func() {
		sDesc(c, p, i18n.T("settings.feishuQr.blockedHint", "Blocked recently. Click one to add it to the allowlist"), 0)
		ui.Row(c).Wrap().Gap(sgIconX).Children(func() {
			for _, r := range rows {
				label := r.ID
				if r.Preview != "" {
					label = "“" + r.Preview + "” — " + r.ID
				}
				b := ui.ButtonBase(c.Key("b-"+r.ID)).Padding(sgTextY, sgIconX).Radius(radiusMd).AlignItems(ui.Center).Label(label)
				if b.Hovered() {
					b.Background(p.Muted.Alpha(0.8))
				} else {
					b.Background(p.Muted)
				}
				b.Transition(colorFade(hoverDuration)).Children(func() {
					ui.Text(c, label).Font(theme.FontMono).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground)
				})
				if b.Clicked() {
					chUpdate(&a.sw, section, key, chAnyList(append(append([]string{}, ids...), r.ID)))
				}
			}
		})
	})
}
