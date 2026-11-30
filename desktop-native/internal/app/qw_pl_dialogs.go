package app

import (
	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The plugin modals of App.tsx: PluginInputBoxModal, PluginQuickPickModal
// and PluginConfirmModal.
//
// FEED: alma-server's /ws/plugins host channel (br_pl_channel.go,
// server-patches/plugins-channel.patch) calls qwPlShowInputBox /
// qwPlShowQuickPick / qwPlShowConfirm / qwPlDismiss, and the respond
// callbacks POST /api/plugins/respond.

// qwPlInputBoxRequest is PluginInputBoxRequest.
type qwPlInputBoxRequest struct {
	RequestID   string
	Title       string
	Prompt      string
	Placeholder string
	Value       string
	Password    bool
}

// qwPlQuickPickItem is QuickPickItem.
type qwPlQuickPickItem struct {
	Label       string
	Description string
	Detail      string
	Value       any
}

// qwPlQuickPickRequest is PluginQuickPickRequest.
type qwPlQuickPickRequest struct {
	RequestID   string
	Items       []qwPlQuickPickItem
	Title       string
	Placeholder string
}

// qwPlConfirmRequest is PluginConfirmDialogRequest; Type is "info",
// "warning" or "danger".
type qwPlConfirmRequest struct {
	RequestID    string
	Title        string
	Message      string
	ConfirmLabel string
	CancelLabel  string
	Type         string
}

type qwPlInputState struct {
	req     *qwPlInputBoxRequest
	last    qwPlInputBoxRequest // what the exit animation shows
	respond func(value *string)
	value   string
	focus   bool // select the default value once mounted
	pres    presence
}

type qwPlPickState struct {
	req     *qwPlQuickPickRequest
	last    qwPlQuickPickRequest
	respond func(value any, ok bool)
	hovered int
	pres    presence
}

type qwPlConfirmState struct {
	req     *qwPlConfirmRequest
	last    qwPlConfirmRequest
	respond func(ok bool)
	pres    presence
}

var (
	qwPlInput   qwPlInputState
	qwPlPick    qwPlPickState
	qwPlConfirm qwPlConfirmState
)

// qwPlShowInputBox is pluginInputBox.onShow. respond gets nil on cancel.
// Call on the UI thread, through a.update so the window redraws.
func qwPlShowInputBox(req qwPlInputBoxRequest, respond func(value *string)) {
	qwPlInput.req, qwPlInput.last, qwPlInput.respond = &req, req, respond
	qwPlInput.value, qwPlInput.focus = req.Value, true
}

// qwPlShowQuickPick is pluginQuickPick.onShow. respond gets ok=false on
// cancel (the TSX responds null).
func qwPlShowQuickPick(req qwPlQuickPickRequest, respond func(value any, ok bool)) {
	qwPlPick.req, qwPlPick.last, qwPlPick.respond = &req, req, respond
	qwPlPick.hovered = -1
}

// qwPlShowConfirm is pluginConfirmDialog.onShow.
func qwPlShowConfirm(req qwPlConfirmRequest, respond func(ok bool)) {
	qwPlConfirm.req, qwPlConfirm.last, qwPlConfirm.respond = &req, req, respond
}

// qwPlDismiss is the three onDismiss handlers: the plugin withdrew the
// request, so it closes without a response.
func qwPlDismiss(requestID string) {
	if r := qwPlInput.req; r != nil && r.RequestID == requestID {
		qwPlInput.req, qwPlInput.value = nil, ""
	}
	if r := qwPlPick.req; r != nil && r.RequestID == requestID {
		qwPlPick.req = nil
	}
	if r := qwPlConfirm.req; r != nil && r.RequestID == requestID {
		qwPlConfirm.req = nil
	}
	f2PlPickManyDismiss(requestID) // f2_pl.go
}

// qwPlOverlays mounts the three modals, as App.tsx renders them at its root.
func (a *App) qwPlOverlays(c *ui.Context, p *theme.Palette) {
	// w7_plugin_ui.go: each in the window its request was routed to.
	if a.w7PlHere(w7Pl.input) {
		a.qwPlInputBox(c, p)
	}
	if a.w7PlHere(w7Pl.pick) {
		a.qwPlQuickPick(c, p)
	}
	if a.w7PlHere(w7Pl.many) {
		a.f2PlPickManyModal(c, p) // f2_pl.go: canSelectMany
	}
	if a.w7PlHere(w7Pl.confirm) {
		a.qwPlConfirmDialog(c, p)
	}
}

// qwPlDialogDesc is DialogDescription: text-sm text-gray-500
// (dark:text-gray-400).
func qwPlDialogDesc(c *ui.Context, p *theme.Palette, s string) {
	fg := ui.Hex("#6a7282")
	if p.Dark {
		fg = ui.Hex("#99a1af")
	}
	ui.Text(c, s).FontSize(textSm).LineHeight(lhSm).TextColor(fg)
}

// qwPlDialogTitle is DialogTitle: text-base font-medium leading-none
// tracking-tight text-gray-700 (dark:text-gray-200).
func qwPlDialogTitle(c *ui.Context, p *theme.Palette, s string) {
	fg := ui.Hex("#364153")
	if p.Dark {
		fg = ui.Hex("#e5e7eb")
	}
	ui.Text(c, s).FontSize(13).FontWeight(500).LineHeight(1).LetterSpacing(-0.325).TextColor(fg)
}

func (a *App) qwPlInputBox(c *ui.Context, p *theme.Palette) {
	st := &qwPlInput
	open := st.req != nil
	cancel := func() {
		if st.req == nil {
			return
		}
		if st.respond != nil {
			st.respond(nil)
		}
		st.req, st.value = nil, ""
		c.AnimationFrame() // play the exit
	}
	submit := func() {
		if st.req == nil {
			return
		}
		v := st.value
		if st.respond != nil {
			st.respond(&v)
		}
		st.req, st.value = nil, ""
		c.AnimationFrame() // play the exit
	}
	r := st.last
	g3Dialog(c, p, "qw-pl-input", &st.pres, open, cancel, func() {
		// DialogHeader: px-5 pt-5 pb-3 space-y-1.5.
		ui.Column(c).Padding(16.25, 16.25, 9.75, 16.25).Gap(4.875).Children(func() {
			title := r.Title
			if title == "" {
				title = i18n.T("common.input", "Input")
			}
			qwPlDialogTitle(c, p, title)
			if r.Prompt != "" {
				qwPlDialogDesc(c, p, r.Prompt)
			}
		})
		// <div className="py-2">: no px, so the input meets the panel's
		// edges as it does in Electron.
		ui.Column(c).Padding(6.5, 0).Children(func() {
			in := g3Input(c.Key("qw-pl-input-field"), p, &st.value, r.Placeholder)
			if r.Password {
				in.Password()
			}
			in.AutoFocus().OnSubmit(submit)
			if st.focus && open {
				// focus() then select(): the default value is selected.
				st.focus = false
				in.SetTextSelection(0, len([]rune(st.value)))
			}
		})
		// DialogFooter flex-row justify-end gap-2 sm:gap-2 (plus
		// sm:space-x-2): 13 between the buttons.
		ui.Row(c).Padding(9.75, 16.25, 16.25, 16.25).Justify(ui.End).Gap(13).Children(func() {
			if g3Button(c, p, false, i18n.T("common.cancel", "Cancel"), false).Clicked() {
				cancel()
			}
			if sButton(c, p, btnPrimary, i18n.T("common.submit", "Submit"), false).Clicked() {
				submit()
			}
		})
	})
}

func (a *App) qwPlQuickPick(c *ui.Context, p *theme.Palette) {
	st := &qwPlPick
	open := st.req != nil
	cancel := func() {
		if st.req == nil {
			return
		}
		if st.respond != nil {
			st.respond(nil, false)
		}
		st.req = nil
		c.AnimationFrame() // play the exit
	}
	pick := func(it qwPlQuickPickItem) {
		if st.req == nil {
			return
		}
		if st.respond != nil {
			st.respond(it.Value, true)
		}
		st.req = nil
		c.AnimationFrame() // play the exit
	}
	r := st.last
	g3Dialog(c, p, "qw-pl-pick", &st.pres, open, cancel, func() {
		holder := ui.Column(c.Key("qw-pl-pick-body"))
		if open && len(r.Items) > 0 {
			// window keydown: arrows wrap, Enter takes the highlighted row.
			n := len(r.Items)
			switch {
			case holder.OverlayShortcut(0, ui.KeyDown):
				st.hovered = (st.hovered + 1) % n
			case holder.OverlayShortcut(0, ui.KeyUp):
				st.hovered = (st.hovered - 1 + n) % n
			case st.hovered >= 0 && st.hovered < n && holder.OverlayShortcut(0, ui.KeyEnter):
				pick(r.Items[st.hovered])
			}
		}
		holder.Children(func() {
			// DialogHeader px-4 pt-4 pb-2.
			ui.Column(c).Padding(13, 13, 6.5, 13).Gap(4.875).Children(func() {
				title := r.Title
				if title == "" {
					title = "Select an option"
				}
				qwPlDialogTitle(c, p, title)
				if r.Placeholder != "" {
					qwPlDialogDesc(c, p, r.Placeholder)
				}
			})
			ui.Scroll(c.Key("qw-pl-pick-list")).MaxHeight(300).Children(func() {
				for i, it := range r.Items {
					row := ui.Column(c.Key(i)).Padding(6.5, 13).Cursor(ui.CursorPointer).Transition(colorFade(hoverDuration))
					if row.Hovered() && open && st.hovered != i {
						st.hovered = i // onMouseEnter
					}
					if st.hovered == i || row.Hovered() {
						row.Background(p.Muted)
					}
					if open && row.Clicked() {
						pick(it)
					}
					row.Children(func() {
						ui.Text(c, it.Label).FontSize(13).FontWeight(500).LineHeight(1.4).TextColor(g3DialogFg(p))
						if it.Description != "" {
							ui.Text(c, it.Description).FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground)
						}
						if it.Detail != "" {
							ui.Text(c, it.Detail).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).Margin(3.25, 0, 0, 0)
						}
					})
				}
			})
		})
	})
}

func (a *App) qwPlConfirmDialog(c *ui.Context, p *theme.Palette) {
	st := &qwPlConfirm
	open := st.req != nil
	answer := func(ok bool) {
		if st.req == nil {
			return
		}
		if st.respond != nil {
			st.respond(ok)
		}
		st.req = nil
		c.AnimationFrame() // play the exit
	}
	r := st.last
	title := r.Title
	if title == "" {
		title = i18n.T("common.confirm", "Confirm")
	}
	g3AlertDialog(c, p, "qw-pl-confirm", &st.pres, open, func() { answer(false) }, title, r.Message, func() {
		cancelLabel := r.CancelLabel
		if cancelLabel == "" {
			cancelLabel = i18n.T("common.cancel", "Cancel")
		}
		confirmLabel := r.ConfirmLabel
		if confirmLabel == "" {
			confirmLabel = i18n.T("common.confirm", "Confirm")
		}
		if g3AlertButton(c, p, false, cancelLabel).Clicked() && open {
			answer(false)
		}
		var b ui.Element
		if r.Type == "danger" {
			b = g3AlertButton(c, p, true, confirmLabel)
		} else {
			b = qwPlActionButton(c, p, r.Type == "warning", confirmLabel)
		}
		if b.Clicked() && open {
			answer(true)
		}
	})
}

// qwPlActionButton is AlertDialogAction: Button default (bg-primary
// text-primary-foreground hover:bg-primary/90), or with the warning
// override bg-yellow-500 text-white hover:bg-yellow-600. h-9 px-4
// rounded-md.
func qwPlActionButton(c *ui.Context, p *theme.Palette, warning bool, label string) ui.Element {
	b := ui.ButtonBase(c).Height(swControlH).Padding(0, 13).Radius(12.125).Justify(ui.Center).AlignItems(ui.Center).Label(label)
	bg, fg := p.Primary, p.PrimaryForeground
	if b.Hovered() {
		bg = p.Primary.Alpha(0.9)
	}
	if warning {
		bg, fg = ui.Hex("#c9b48b"), ui.Hex("#ffffff")
		if b.Hovered() {
			bg = ui.Hex("#ae9371")
		}
	}
	b.Background(bg).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.05)).Transition(colorFade(hoverDuration))
	return b.Children(func() {
		ui.Text(c, label).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(fg).MaxLines(1)
	})
}
