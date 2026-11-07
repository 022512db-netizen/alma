package app

import (
	"errors"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// pjSnippetState is CreateSnippetDialog's state.
type pjSnippetState struct {
	open      bool
	pres      presence
	threadID  string
	anchors   []string
	title     string
	aiSummary bool
	busy      bool
	focused   bool
	onCreated func()
}

// pjBundleState is CreateBundleDialog's state.
type pjBundleState struct {
	open      bool
	pres      presence
	threadID  string
	anchors   []string
	name      string
	asSeed    bool
	saving    bool
	slotError bool
	focused   bool
	onCreated func()
}

// pjOpenSnippetDialog opens "Create snippet from N turn(s)" for the
// selected turns' anchor messages; onCreated (optional) runs on success.
func (a *App) pjOpenSnippetDialog(threadID string, anchorIDs []string, onCreated func()) {
	st := &a.pj().snip
	*st = pjSnippetState{open: true, pres: st.pres, threadID: threadID, anchors: append([]string(nil), anchorIDs...), onCreated: onCreated}
}

// pjOpenBundleDialog opens "Create a record bundle (N cards)".
func (a *App) pjOpenBundleDialog(threadID string, anchorIDs []string, onCreated func()) {
	st := &a.pj().bundle
	*st = pjBundleState{open: true, pres: st.pres, threadID: threadID, anchors: append([]string(nil), anchorIDs...), asSeed: true, onCreated: onCreated}
}

// pjDlgTitleIcon is DialogTitle "flex items-center gap-2 text-sm font-medium" with an icon.
func pjDlgTitleIcon(c *ui.Context, p *theme.Palette, icon *ui.SVG, title string, pad ...float32) {
	if len(pad) == 0 {
		pad = []float32{16.25, 16.25, 9.75, 16.25}
	}
	ui.Row(c).Padding(pad...).AlignItems(ui.Center).Gap(6.5).Shrink(0).MinHeight(pad[0] + pad[2] + 16.25).Children(func() { // h3 is text-sm's 16.25 line (cz)
		fg := pjTitleColor(p)
		if icon != nil {
			ui.Icon(c, icon).Size(15, 15).TextColor(fg).Shrink(0) // lucide size={15} (cz)
		}
		ui.Text(c, title).FontSize(textSm).FontWeight(500).LineHeight(lhSm).LetterSpacing(-0.28).TextColor(fg).MaxLines(1).Ellipsis("…").Shrink(1)
	})
}

func (a *App) pjSnippetDialog(c *ui.Context, p *theme.Palette) {
	st := &a.pj().snip
	T := i18n.T
	close := func() { st.open = false }
	create := func() {
		if st.busy || a.client == nil {
			return
		}
		st.busy = true
		cl, th, anchors, title, ai := a.client, st.threadID, st.anchors, strings.TrimSpace(st.title), st.aiSummary
		go func() {
			r, err := cl.PjSnippetFromTurns(a.ctx, th, anchors, title, ai)
			a.update(func() {
				st.busy = false
				if err != nil {
					a.showError(pjErr(err))
					return
				}
				a.pjInsertToken(r.Title, r.URI)
				a.showSuccess(T("references.snippetDialog.created", "Snippet “{{title}}” created — token added to composer", "title", r.Title), "")
				if st.onCreated != nil {
					st.onCreated()
				}
				st.open = false
			})
		}()
	}
	pjDialog(c, p, "pj-snippet", &st.pres, st.open, close, pjDlgOpts{w: 440, top: -1}, func() {
		pjDlgTitleIcon(c, p, pjiQuote, T("references.snippetDialog.title", "Create snippet from {{count}} turn(s)", "count", len(st.anchors)))
		ui.Column(c).Gap(13).Padding(6.5, 19.5).Children(func() {
			ui.Column(c).Gap(9.75).Children(func() { // the inline label's line box sits 22.75 above the input (cz)
				ui.Text(c, T("references.snippetDialog.nameLabel", "Name")).FontSize(textXs).FontWeight(500).LineHeight(lhXs).TextColor(p.MutedForeground)
				in := g3Input(c.Key("name"), p, &st.title, T("references.snippetDialog.namePlaceholder", "Leave empty to let AI name it")).
					OnSubmit(create)
				if r := []rune(st.title); len(r) > 80 { // maxLength=80
					st.title = string(r[:80])
				}
				if !st.focused && st.open {
					in.Focus()
					st.focused = true
				}
			})
			if sCheckbox(c.Key("ai"), p, T("references.snippetDialog.aiSummary", "Also generate an AI summary (original content is kept)"), st.aiSummary, false) {
				st.aiSummary = !st.aiSummary
			}
			ui.Text(c, T("references.snippetDialog.hint", "")).FontSize(textXs).LineHeight(1.625).TextColor(p.MutedForeground)
		})
		g3DialogFooter(c, func() {
			if g3Button(c.Key("cancel"), p, false, T("common.cancel", "Cancel"), st.busy).Clicked() {
				close()
			}
			if pjPrimaryBtn(c.Key("create"), p, T("references.snippetDialog.create", "Create"), st.busy, st.busy, false).Clicked() {
				create()
			}
		})
	})
}

// pjPrimaryBtn is Button default (or sm) with an optional leading spinner.
func pjPrimaryBtn(c *ui.Context, p *theme.Palette, label string, disabled, spinning, small bool) ui.Element {
	h, px := float32(swControlH), float32(11.7)
	if small {
		h, px = 26, 9.75
	}
	b := ui.ButtonBase(c).Height(h).Padding(0, px).Radius(swCardRadius).Justify(ui.Center).AlignItems(ui.Center).Gap(4.875).
		Label(label).Disabled(disabled)
	polDenBtn(b, h, label == "")
	bg := p.Primary
	if b.Hovered() && !disabled {
		bg = p.Primary.Alpha(0.9)
	}
	b.Background(bg).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.05)).Transition(colorFade(hoverDuration))
	return b.Children(func() {
		if spinning {
			pjSpinner(c, 11.375, p.PrimaryForeground)
		}
		if label != "" {
			ui.Text(c, label).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.PrimaryForeground).MaxLines(1)
		}
	})
}

// pjGhostBtn is Button ghost (sm when small).
func pjGhostBtn(c *ui.Context, p *theme.Palette, label string, disabled, small bool) ui.Element {
	if !small {
		return g3Button(c, p, false, label, disabled)
	}
	b := ui.ButtonBase(c).Height(26).Padding(0, 9.75).Radius(swCardRadius).Justify(ui.Center).AlignItems(ui.Center).Label(label).Disabled(disabled)
	polDenBtn(b, 26, false)
	if b.Hovered() && !disabled {
		b.Background(p.Muted.Alpha(0.5))
	}
	b.Transition(colorFade(hoverDuration))
	return b.Children(func() {
		ui.Text(c, label).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(g3DialogFg(p)).MaxLines(1)
	})
}

func (a *App) pjBundleDialog(c *ui.Context, p *theme.Palette) {
	st := &a.pj().bundle
	T := i18n.T
	close := func() { st.open = false }
	submit := func() {
		name := strings.TrimSpace(st.name)
		if (st.asSeed && name == "") || st.saving || a.client == nil {
			return
		}
		st.saving, st.slotError = true, false
		cl, th, anchors, seed := a.client, st.threadID, st.anchors, st.asSeed
		go func() {
			id, err := cl.PjCreateBundle(a.ctx, th, anchors, name)
			if err == nil && seed {
				err = cl.PjCreateSeed(a.ctx, name, th, []string{id})
			}
			a.update(func() {
				st.saving = false
				if err != nil {
					var ce *api.PjCodeError
					if errors.As(err, &ce) && ce.Code == "slots_full" {
						st.slotError = true
					}
					return
				}
				if st.onCreated != nil {
					st.onCreated()
				}
				st.open, st.name = false, ""
			})
		}()
	}
	pjDialog(c, p, "pj-bundle", &st.pres, st.open, close, pjDlgOpts{w: 420, top: -1}, func() {
		pjHeader(c, p, T("crystal.bundleTitle", "Create a record bundle ({{count}} cards)", "count", len(st.anchors)),
			T("crystal.bundleSubtitle", "A bundle keeps pointers to the original cards only — nothing is copied."))
		ui.Column(c).Gap(9.75).Padding(3.25, 19.5).Children(func() {
			in := g3Input(c.Key("name"), p, &st.name, T("crystal.bundleNamePlaceholder", "Observation direction (required for a seed)")).OnSubmit(submit)
			if !st.focused && st.open {
				in.Focus()
				st.focused = true
			}
			row := ui.ButtonBase(c.Key("seed")).AlignItems(ui.Center).Gap(6.5).AlignSelf(ui.Start).Label(T("crystal.bundleAsSeed", ""))
			row.Children(func() {
				box := ui.Box(c).Size(10.4, 10.4).Radius(2.4).Shrink(0).Justify(ui.Center).AlignItems(ui.Center)
				if st.asSeed {
					box.Background(p.Primary)
				} else {
					box.Border(1, p.MutedForeground)
				}
				box.Children(func() {
					if st.asSeed {
						ui.Icon(c, pjiCheck).Size(8.9, 8.9).TextColor(p.PrimaryForeground)
					}
				})
				ui.Text(c, T("crystal.bundleAsSeed", "Also plant a seed to observe future turns (takes 1 slot)")).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
			})
			if row.Clicked() {
				st.asSeed = !st.asSeed
			}
			if st.slotError {
				ui.Text(c, T("crystal.slotsFull", "All 3 slots are taken — recall a seed in the dock first.")).FontSize(textXs).LineHeight(lhXs).TextColor(p.Destructive)
			}
		})
		g3DialogFooter(c, func() {
			if pjGhostBtn(c.Key("cancel"), p, T("common.cancel", "Cancel"), false, true).Clicked() {
				close()
			}
			label := T("common.create", "Create")
			if st.saving {
				label = ""
			}
			if pjPrimaryBtn(c.Key("create"), p, label, st.saving || (st.asSeed && strings.TrimSpace(st.name) == ""), st.saving, true).Clicked() {
				submit()
			}
		})
	})
}
