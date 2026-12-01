package app

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// EmailChannelSettings.tsx: the mailbox accounts card (with its add
// form) and the inbox card with its status filter, expandable items and
// draft confirm-send.

var chEmerald = ui.Hex("#648c79")  // text-emerald-600
var chEmerald5 = ui.Hex("#7ba791") // bg-emerald-500
var chAmber = ui.Hex("#b08b70")    // text-amber-600

type chEmailForm struct {
	name, email, imapHost, imapPort, smtpHost, smtpPort, username, password string
	imapTLS, smtpTLS                                                        bool
	// What the address last filled in: a field still holding it follows
	// the address as it is typed, one the user changed is left alone
	// (Discord: Melvin — typing user@gmail.com froze the host at "imap.g").
	autoIMAP, autoSMTP, autoUser string
}

// chEmailFill fills username and hosts from the address. A field is
// filled while it is empty or still holds what the address filled in.
func (f *chEmailForm) chEmailFill() {
	at := strings.Index(f.email, "@")
	if at < 0 {
		return
	}
	domain := f.email[at+1:]
	if f.username == "" || f.username == f.autoUser {
		f.username, f.autoUser = f.email, f.email
	}
	if domain == "" {
		return
	}
	if f.imapHost == "" || f.imapHost == f.autoIMAP {
		f.imapHost, f.autoIMAP = "imap."+domain, "imap."+domain
	}
	if f.smtpHost == "" || f.smtpHost == f.autoSMTP {
		f.smtpHost, f.autoSMTP = "smtp."+domain, "smtp."+domain
	}
}

// chEmailFormOf is the form for editing a saved mailbox; the password
// stays empty and an empty one keeps the saved password.
func chEmailFormOf(acc api.CHEmailAccount) chEmailForm {
	port := func(n, def int) string {
		if n == 0 {
			n = def
		}
		return strconv.Itoa(n)
	}
	return chEmailForm{
		name: acc.Name, email: acc.Email, username: acc.Username,
		imapHost: acc.IMAPHost, imapPort: port(acc.IMAPPort, 993), imapTLS: acc.IMAPSecure,
		smtpHost: acc.SMTPHost, smtpPort: port(acc.SMTPPort, 465), smtpTLS: acc.SMTPSecure,
	}
}

// chEmailHostMsg names the host in a test failure ("IMAP: EOF" →
// "IMAP imap.g:993: EOF"), so a wrong host is plain to see.
func chEmailHostMsg(msg string, f chEmailForm) string {
	hp := func(h, p, def string) string {
		if p == "" {
			p = def
		}
		return strings.TrimSpace(h) + ":" + p
	}
	msg = strings.Replace(msg, "IMAP: ", "IMAP "+hp(f.imapHost, f.imapPort, "993")+": ", 1)
	return strings.Replace(msg, "SMTP: ", "SMTP "+hp(f.smtpHost, f.smtpPort, "465")+": ", 1)
}

func chNewEmailForm() chEmailForm {
	return chEmailForm{imapPort: "993", smtpPort: "465", imapTLS: true, smtpTLS: true}
}

type chEmailState struct {
	asked      bool
	accounts   []api.CHEmailAccount
	accLoading bool

	showAdd    bool
	editingID  string // the saved mailbox the form edits ("" adds one)
	form       chEmailForm
	formInit   bool
	formBusy   string // "", "test", "save"
	formError  string
	formResult string
	checkingID string

	filter       string
	inbox        []api.CHInboxItem
	inboxFor     string
	inboxLoading bool
	inboxAt      time.Time

	expanded  string
	detail    *api.CHInboxDetail
	itemBusy  string
	itemError string
}

func (a *App) chEmailLoadAccounts(em *chEmailState) {
	client := a.client
	if client == nil {
		return
	}
	go func() {
		list, err := client.CHEmailAccounts(a.ctx)
		a.update(func() {
			em.accLoading = false
			if err == nil {
				em.accounts = list
			}
		})
	}()
}

func (a *App) chEmailLoadInbox(em *chEmailState) {
	client := a.client
	if client == nil {
		return
	}
	status := em.filter
	em.inboxFor, em.inboxAt = status, time.Now()
	go func() {
		list, err := client.CHEmailInbox(a.ctx, status, 50)
		a.update(func() {
			if em.inboxFor != status {
				return
			}
			em.inboxLoading = false
			if err == nil {
				em.inbox = list
			}
		})
	}()
}

func (a *App) chEmailLoadDetail(em *chEmailState, id string) {
	client := a.client
	if client == nil {
		return
	}
	go func() {
		d, err := client.CHEmailItem(a.ctx, id)
		a.update(func() {
			if em.expanded != id {
				return
			}
			em.detail = d
			if err != nil {
				em.detail = nil
			}
		})
	}()
}

func (f *chEmailForm) payload() map[string]any {
	port := func(s string, def int) int {
		if n, err := strconv.Atoi(s); err == nil && n != 0 {
			return n
		}
		return def
	}
	m := map[string]any{
		"email": f.email, "imapHost": f.imapHost, "imapPort": port(f.imapPort, 993), "imapSecure": f.imapTLS,
		"smtpHost": f.smtpHost, "smtpPort": port(f.smtpPort, 465), "smtpSecure": f.smtpTLS, "password": f.password,
	}
	if f.name != "" {
		m["name"] = f.name
	}
	m["username"] = f.username
	if f.username == "" {
		m["username"] = f.email
	}
	return m
}

func (a *App) chEmail(c *ui.Context, p *theme.Palette, st *chState) {
	em := &st.em
	if !em.formInit {
		em.form, em.formInit, em.filter = chNewEmailForm(), true, "pending"
	}
	if !em.asked && a.client != nil {
		em.asked, em.accLoading, em.inboxLoading = true, true, true
		a.chEmailLoadAccounts(em)
		a.chEmailLoadInbox(em)
	}
	sStack(c, sgCardGap, func() {
		a.chEmailAccounts(c.Key("em-acc"), p, em)
		a.chEmailInbox(c.Key("em-inbox"), p, em)
	})
}

// chH3Icon is h3.flex.items-center.gap-2.text-lg.font-medium with an 18
// icon in the heading's own color.
func chH3Icon(c *ui.Context, p *theme.Palette, icon *ui.SVG, title string) {
	ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, icon).Size(18, 18).Shrink(0).TextColor(p.Foreground)
		sH3(c, p, title, 0)
	})
}

// chGhostIcon is Button size="icon" variant="ghost" className="h-8 w-8".
func chGhostIcon(c *ui.Context, p *theme.Palette, icon *ui.SVG, label string, fg, hoverFg ui.Color, disabled, spin bool) ui.Element {
	b := ui.ButtonBase(c).Size(26, 26).Shrink(0).Radius(swCardRadius).Justify(ui.Center).AlignItems(ui.Center).
		Label(label).Tooltip(label).Disabled(disabled)
	col := fg
	if b.Hovered() && !disabled {
		b.Background(hoverFill(p))
		col = hoverFg
	}
	col = fadeColor(b, fgKey{}, col, hoverDuration)
	b.Transition(colorFade(hoverDuration))
	return b.Children(func() {
		ic := ui.Icon(c, icon).Size(13, 13).TextColor(col)
		if spin {
			ic.Rotate(spinDeg(b, "spin", time.Second))
		}
	})
}

func (a *App) chEmailAccounts(c *ui.Context, p *theme.Palette, em *chEmailState) {
	T := i18n.T
	f := &em.form
	chCard(c, p, sgStackY, func() {
		ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.Center).Gap(sgCardListGap).Children(func() {
			ui.Column(c).Shrink(1).MinWidth(0).Children(func() {
				chH3Icon(c, p, siChMail, T("channels.email.title", "Email Accounts"))
				ui.Text(c, T("channels.email.description", "")).FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground).Margin(sgTextY, 0, 0, 0)
			})
			if wsButton(c.Key("add-acc"), p, btnOutline, siChPlus, sgTight, T("channels.email.addAccount", "Add account"), 26, false, false).Clicked() {
				if em.showAdd && em.editingID == "" {
					em.showAdd = false
				} else {
					em.form, em.editingID, em.showAdd, em.formError, em.formResult = chNewEmailForm(), "", true, "", ""
				}
			}
		})
		if em.showAdd {
			ui.Column(c.Key("em-form")).Gap(sgCardListGap).Padding(sgStackY).Radius(swCardRadius).Border(1, p.Border).Children(func() {
				field := func(key string, v *string, ph string, w float32) ui.Element {
					in := g2Input(c.Key(key), p, v, ph, 0)
					if w > 0 {
						in.Width(w).Shrink(0)
					} else {
						in.Grow(1).Basis(0).MinWidth(0)
					}
					return in
				}
				hostRow := func(key string, host, port *string, hostPh, portPh string, tls *bool) {
					ui.Row(c.Key(key)).Gap(sgIconX).AlignItems(ui.Center).Grow(1).Basis(0).MinWidth(0).Children(func() {
						field(key+"-host", host, hostPh, 0)
						field(key+"-port", port, portPh, 65)
						ui.Row(c).Gap(sgTextY).AlignItems(ui.Center).Shrink(0).Children(func() {
							if sSwitch(c, p, key+" TLS", *tls) {
								*tls = !*tls
							}
							ui.Text(c, "TLS").FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
						})
					})
				}
				ui.Column(c).Gap(sgCardListGap).Children(func() {
					ui.Row(c).Gap(sgCardListGap).Children(func() {
						field("name", &f.name, T("channels.email.accountName", "Account name"), 0)
						prev := f.email
						in := field("email", &f.email, "you@example.com", 0)
						if in.Changed() && f.email != prev {
							f.chEmailFill()
						}
					})
					ui.Row(c).Gap(sgCardListGap).Children(func() {
						hostRow("imap", &f.imapHost, &f.imapPort, "imap.example.com", "993", &f.imapTLS)
						hostRow("smtp", &f.smtpHost, &f.smtpPort, "smtp.example.com", "465", &f.smtpTLS)
					})
					ui.Row(c).Gap(sgCardListGap).Children(func() {
						field("user", &f.username, T("channels.email.username", "Username"), 0)
						field("pass", &f.password, T("channels.email.password", "Password"), 0).Password()
					})
				})
				sDesc(c, p, T("channels.email.passwordHint", ""), 0)
				ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).Children(func() {
					busy := em.formBusy != ""
					noPass := f.password == "" && em.editingID == ""
					if wsButton(c.Key("test"), p, btnOutline, nil, sgTight, T("channels.email.test", "Test connection"), 26,
						busy || f.email == "" || noPass, em.formBusy == "test").Clicked() {
						a.chEmailTest(em)
					}
					saveLabel := T("channels.email.save", "Connect")
					if em.editingID != "" {
						saveLabel = T("common.save", "Save")
					}
					if wsButton(c.Key("save"), p, btnPrimary, nil, sgTight, saveLabel, 26,
						busy || f.email == "" || noPass || f.imapHost == "" || f.smtpHost == "", em.formBusy == "save").Clicked() {
						a.chEmailSave(em)
					}
					if em.editingID != "" && wsButton(c.Key("cancel"), p, btnGhost, nil, sgTight, T("common.cancel", "Cancel"), 26, busy, false).Clicked() {
						em.form, em.editingID, em.showAdd, em.formError, em.formResult = chNewEmailForm(), "", false, "", ""
					}
					if em.formResult != "" {
						ui.Text(c, em.formResult).FontSize(textXs).LineHeight(lhXs).TextColor(chEmerald)
					}
				})
				if em.formError != "" {
					ui.Text(c, em.formError).FontSize(textXs).LineHeight(lhXs).TextColor(p.Destructive)
				}
			})
		}
		switch {
		case em.accLoading || (a.client == nil && !em.asked):
			ui.Text(c, T("common.loading", "Loading...")).Padding(sgStackY, 0).TextAlign(ui.Center).FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground)
		case len(em.accounts) == 0:
			ui.Text(c, T("channels.email.noAccounts", "No email accounts connected yet.")).Padding(sgStackY, 0).TextAlign(ui.Center).
				FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground)
		default:
			ui.Column(c).Gap(sgIconX).Children(func() {
				for _, acc := range em.accounts {
					a.chEmailAccountRow(c.Key("acc-"+acc.ID), p, em, acc)
				}
			})
		}
	})
}

func (a *App) chEmailAccountRow(c *ui.Context, p *theme.Palette, em *chEmailState, acc api.CHEmailAccount) {
	T := i18n.T
	update := func(patch map[string]any) {
		client := a.client
		if client == nil {
			return
		}
		go func() {
			_ = client.CHEmailUpdate(a.ctx, acc.ID, patch)
			a.update(func() { a.chEmailLoadAccounts(em) })
		}()
	}
	ui.Row(c).Gap(sgCardListGap).AlignItems(ui.Center).Padding(sgListItemPad).Radius(swCardRadius).Border(1, p.Border).Children(func() {
		dot := p.MutedForeground.Alpha(0.4)
		switch acc.Status {
		case "connected":
			dot = chEmerald5
		case "error":
			dot = p.Destructive
		}
		tip := acc.StatusError
		if tip == "" {
			tip = acc.Status
		}
		ui.Box(c).Size(6.5, 6.5).Shrink(0).Radius(3.25).Background(dot).Tooltip(tip)
		ui.Column(c).Grow(1).MinWidth(0).Children(func() {
			ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).Children(func() {
				ui.Text(c, acc.Name).FontSize(13).FontWeight(500).LineHeight(1.4).TextColor(p.Foreground).MaxLines(1).Ellipsis("…").Shrink(1)
				if acc.PendingCount > 0 {
					g2Badge(c, T("channels.email.pendingBadge", "{{count}} pending", "count", fmt.Sprint(acc.PendingCount)),
						p.Foreground, p.Secondary, ui.Transparent)
				}
			})
			line := acc.Email
			if acc.StatusError != "" {
				if acc.Status == "error" && acc.IMAPHost != "" {
					line += " · " + acc.IMAPHost
				}
				line += " · " + acc.StatusError
			}
			ui.Text(c, line).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).MaxLines(1).Ellipsis("…")
		})
		bell, bellLabel, bellFg := siChBell, T("channels.email.notifyOn", "Notifications on"), p.Foreground
		if !acc.Notify {
			bell, bellLabel, bellFg = siChBellOff, T("channels.email.notifyOff", "Notifications off"), p.MutedForeground
		}
		if chGhostIcon(c.Key("notify"), p, bell, bellLabel, bellFg, p.Foreground, false, false).Clicked() {
			update(map[string]any{"notify": !acc.Notify})
		}
		checking := em.checkingID == acc.ID
		if chGhostIcon(c.Key("check"), p, siChRefreshCw, T("channels.email.checkNow", "Check now"), p.Foreground, p.Foreground, checking, checking).Clicked() && !checking {
			a.chEmailCheck(em, acc.ID)
		}
		if chGhostIcon(c.Key("edit"), p, artXIPencil, T("common.edit", "Edit"), p.Foreground, p.Foreground, false, false).Clicked() {
			em.form, em.editingID, em.showAdd, em.formError, em.formResult = chEmailFormOf(acc), acc.ID, true, "", ""
		}
		if sSwitch(c, p, acc.Name, acc.Enabled) {
			update(map[string]any{"enabled": !acc.Enabled})
		}
		if chGhostIcon(c.Key("delete"), p, siChTrash2, T("common.delete", "Delete"), p.MutedForeground, p.Destructive, false, false).Clicked() {
			client := a.client
			if client != nil {
				go func() {
					_ = client.CHEmailDelete(a.ctx, acc.ID)
					a.update(func() { a.chEmailLoadAccounts(em) })
				}()
			}
		}
	})
}

func (a *App) chEmailTest(em *chEmailState) {
	client := a.client
	if client == nil {
		return
	}
	T := i18n.T
	em.formBusy, em.formError, em.formResult = "test", "", ""
	payload, form := em.form.payload(), em.form
	if em.editingID != "" {
		payload["accountId"] = em.editingID
	}
	go func() {
		imap, smtp, msg, err := client.CHEmailTest(a.ctx, payload)
		a.update(func() {
			em.formBusy = ""
			switch {
			case err != nil:
				em.formError = err.Error()
			case imap && smtp:
				em.formResult = T("channels.email.testOk", "IMAP + SMTP OK")
			case msg != "":
				em.formError = chEmailHostMsg(msg, form)
			default:
				em.formError = T("channels.email.testFailed", "Connection test failed")
			}
		})
	}()
}

// chEmailSave tests the settings first and saves only when IMAP and SMTP
// both answer, so a mailbox that cannot connect is never stored and left
// retrying in [error] (Discord: Melvin).
func (a *App) chEmailSave(em *chEmailState) {
	client := a.client
	if client == nil {
		return
	}
	T := i18n.T
	em.formBusy, em.formError, em.formResult = "save", "", ""
	payload, form, id := em.form.payload(), em.form, em.editingID
	test := map[string]any{}
	for k, v := range payload {
		test[k] = v
	}
	if id != "" {
		test["accountId"] = id
	}
	go func() {
		imap, smtp, msg, err := client.CHEmailTest(a.ctx, test)
		if err == nil && imap && smtp {
			msg = ""
			if id != "" {
				err = client.CHEmailUpdate(a.ctx, id, payload)
			} else {
				err = client.CHEmailCreate(a.ctx, payload)
			}
		} else if err == nil {
			if msg == "" {
				msg = T("channels.email.testFailed", "Connection test failed")
			}
			msg = chEmailHostMsg(msg, form)
		}
		a.update(func() {
			em.formBusy = ""
			switch {
			case err != nil:
				em.formError = err.Error()
			case msg != "":
				em.formError = msg
			default:
				em.form, em.editingID, em.showAdd, em.formResult = chNewEmailForm(), "", false, ""
				a.chEmailLoadAccounts(em)
			}
		})
	}()
}

func (a *App) chEmailCheck(em *chEmailState, id string) {
	client := a.client
	if client == nil {
		return
	}
	em.checkingID = id
	go func() {
		err := client.CHEmailCheck(a.ctx, id)
		a.update(func() {
			em.checkingID = ""
			if err != nil {
				return // w7: origin refreshes only on success (the status dot shows the failure)
			}
			a.chEmailLoadAccounts(em)
			a.chEmailLoadInbox(em)
		})
	}()
}

type chFilterBgKey struct{}

func (a *App) chEmailInbox(c *ui.Context, p *theme.Palette, em *chEmailState) {
	T := i18n.T
	chCard(c, p, sgStackY, func() {
		ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.Center).Children(func() {
			chH3Icon(c, p, siChInbox, T("channels.email.inboxTitle", "Inbox (raw material)"))
			ui.Row(c).Gap(sgTextY).Children(func() {
				for _, f := range []string{"pending", "done", "dismissed"} {
					label := T("channels.email.status_"+f, strings.ToUpper(f[:1])+f[1:])
					b := ui.ButtonBase(c.Key("f-"+f)).Padding(sgTextY, sgInlineX).Radius(swCardRadius).Label(label)
					fg := p.MutedForeground
					switch {
					case em.filter == f:
						b.Background(p.Primary.Alpha(0.1))
						fg = p.Primary
					case b.Hovered():
						b.Background(p.Muted)
						fg = p.Foreground
					}
					fg = fadeColor(b, fgKey{}, fg, hoverDuration)
					b.Transition(colorFade(hoverDuration)).Children(func() {
						ui.Text(c, label).FontSize(textXs).FontWeight(500).LineHeight(lhXs).TextColor(fg).MaxLines(1)
					})
					if b.Clicked() && em.filter != f {
						em.filter, em.inboxLoading = f, true
						a.chEmailLoadInbox(em)
					}
				}
			})
		})
		sDesc(c, p, T("channels.email.inboxHint", ""), sgFieldY)
		switch {
		case em.inboxLoading || (a.client == nil && !em.asked):
			ui.Text(c, T("common.loading", "Loading...")).Padding(sgStackY, 0).TextAlign(ui.Center).FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground)
		case len(em.inbox) == 0:
			ui.Text(c, T("channels.email.inboxEmpty", "Nothing here.")).Padding(sgEmptyPadY, 0).TextAlign(ui.Center).
				FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground)
		default:
			ui.Column(c).Gap(sgTight).Children(func() {
				for _, it := range em.inbox {
					a.chEmailItem(c.Key("item-"+it.ID), p, em, it)
				}
			})
		}
	})
}

func (a *App) chEmailItem(c *ui.Context, p *theme.Palette, em *chEmailState, it api.CHInboxItem) {
	T := i18n.T
	ui.Column(c).Radius(swCardRadius).Border(1, p.Border).Clip().Children(func() {
		b := ui.ButtonBase(c.Key("head")).Padding(sgIconX, sgListItemPad).Gap(sgIconX).AlignItems(ui.Center).Label(it.Subject)
		if b.Hovered() {
			b.Background(p.Muted)
		}
		b.Transition(colorFade(hoverDuration)).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				subj := it.Subject
				if subj == "" {
					subj = T("channels.email.noSubject", "(no subject)")
				}
				ui.Text(c, subj).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground).MaxLines(1).Ellipsis("…").TextAlign(ui.Start)
				from := it.From
				if from == "" {
					from = "?"
				}
				if it.Snippet != "" {
					from += " — " + it.Snippet
				}
				ui.Text(c, from).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).MaxLines(1).Ellipsis("…").TextAlign(ui.Start)
			})
			if it.AttachmentCount > 0 {
				ui.Row(c).Gap(sgChipPadY).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, siChPaperclip).Size(9.75, 9.75).TextColor(p.MutedForeground)
					ui.Text(c, fmt.Sprint(it.AttachmentCount)).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
				})
			}
			if it.HasDraft && it.SentAt == "" {
				g2Badge(c, T("channels.email.draftBadge", "Draft"), chAmber, ui.Color{}, p.Border)
			}
			ui.Text(c, it.ID).Font(theme.FontMono).FontSize(8.9375).LineHeight(1.4).TextColor(p.MutedForeground).MaxLines(1).Shrink(0)
		})
		if b.Clicked() {
			if em.expanded == it.ID {
				em.expanded, em.detail = "", nil
			} else {
				em.expanded, em.detail = it.ID, nil
				a.chEmailLoadDetail(em, it.ID)
			}
		}
		if em.expanded == it.ID {
			a.chEmailDetail(c.Key("detail"), p, em, it.ID)
		}
	})
}

func (a *App) chEmailItemAction(em *chEmailState, id string, fn func() error) {
	em.itemBusy, em.itemError = id, ""
	go func() {
		err := fn()
		a.update(func() {
			em.itemBusy = ""
			if err != nil {
				em.itemError = err.Error()
				return // w7: origin refreshes only after a successful action
			}
			a.chEmailLoadInbox(em)
			if em.expanded != "" {
				a.chEmailLoadDetail(em, em.expanded)
			}
		})
	}()
}

func (a *App) chEmailDetail(c *ui.Context, p *theme.Palette, em *chEmailState, id string) {
	T := i18n.T
	client := a.client
	d := em.detail
	busy := em.itemBusy == id
	ui.Column(c).Gap(sgIconX).Padding(sgInlineX, sgListItemPad).BorderWidth(1, 0, 0, 0).BorderColor(p.Border).Children(func() {
		if d == nil {
			box := ui.Box(c).Size(13, 13)
			box.Children(func() { g2Spinner(c, box, 13, p.MutedForeground) })
			return
		}
		sDesc(c, p, d.FromAddr+" → "+strings.Join(d.ToAddrs, ", ")+" · "+d.Date, 0)
		ui.Scroll(c.Key("body")).MaxHeight(156).Radius(3.25).Background(p.Muted.Alpha(0.5)).Padding(sgIconX).Children(func() {
			ui.Text(c, d.BodyText).Font(theme.FontMono).FontSize(textXs).LineHeight(lhXs).TextColor(p.Foreground).Wrap()
		})
		if len(d.Attachments) > 0 {
			ui.Column(c).Gap(sgChipPadY).Children(func() {
				for _, at := range d.Attachments {
					ui.Text(c, "📎 "+at.Filename+" — "+at.Path).Font(theme.FontMono).FontSize(8.9375).LineHeight(1.4).
						TextColor(p.MutedForeground).MaxLines(1).Ellipsis("…")
				}
			})
		}
		if d.Draft != nil && d.SentAt == "" {
			bg := ui.Hex("#fffbeb").Alpha(0.5)
			if p.Dark {
				bg = ui.Hex("#451a03").Alpha(0.2)
			}
			ui.Column(c.Key("draft")).Gap(sgTight).Padding(sgInlineX).Radius(radiusMd).Border(1, ui.Hex("#dacca2").Alpha(0.6)).Background(bg).Children(func() {
				ui.Text(c, T("channels.email.draftTo", "To: {{to}}", "to", strings.Join(d.Draft.To, ", "))+" — "+d.Draft.Subject).
					FontSize(textXs).FontWeight(500).LineHeight(lhXs).TextColor(p.Foreground)
				ui.Scroll(c.Key("draft-body")).MaxHeight(104).Children(func() {
					ui.Text(c, d.Draft.Body).Font(theme.FontMono).FontSize(textXs).LineHeight(lhXs).TextColor(p.Foreground).Wrap()
				})
				ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).Children(func() {
					icon := siChSend
					if busy {
						icon = nil
					}
					if wsButton(c.Key("send"), p, btnPrimary, icon, sgTight, T("channels.email.confirmSend", "Confirm & send"), 26, busy, busy).Clicked() && !busy && client != nil {
						a.chEmailItemAction(em, id, func() error { return client.CHEmailSendDraft(a.ctx, id) })
					}
					if wsButton(c.Key("discard"), p, btnGhost, siChX, sgTight, T("channels.email.discardDraft", "Discard draft"), 26, busy, false).Clicked() && !busy && client != nil {
						a.chEmailItemAction(em, id, func() error { return client.CHEmailClearDraft(a.ctx, id) })
					}
				})
			})
		}
		if d.SentAt != "" {
			ui.Text(c, T("channels.email.sentAt", "Sent {{at}}", "at", d.SentAt)).FontSize(textXs).LineHeight(lhXs).TextColor(chEmerald)
		}
		ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).Children(func() {
			set := func(status string) {
				if client != nil && !busy {
					a.chEmailItemAction(em, id, func() error { return client.CHEmailSetStatus(a.ctx, id, status) })
				}
			}
			if d.Status != "done" {
				if sButton(c.Key("done"), p, btnOutlineSm, T("channels.email.markDone", "Mark done"), busy).Clicked() {
					set("done")
				}
			}
			if d.Status == "pending" {
				if mgBtn(c.Key("dismiss"), p, btnOpt{V: btnGhost, Sm: true, Label: T("channels.email.dismiss", "Dismiss"), Disabled: busy}).Clicked() {
					set("dismissed")
				}
			} else if mgBtn(c.Key("reopen"), p, btnOpt{V: btnGhost, Sm: true, Label: T("channels.email.reopen", "Reopen"), Disabled: busy}).Clicked() {
				set("pending")
			}
		})
		if em.itemError != "" && em.itemBusy == "" {
			ui.Text(c, em.itemError).FontSize(textXs).LineHeight(lhXs).TextColor(p.Destructive)
		}
	})
}
