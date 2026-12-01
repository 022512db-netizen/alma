package app

// w1_mentions.go: MentionInspector's snippet dialogs — "Rename snippet"
// (a Dialog: name, hint, Cancel / Save with a spinner) and "Delete this
// snippet?" (an AlertDialog naming it, the outline destructive action with
// a spinner), each toasting its outcome and revalidating the reference
// picker and the chips' resolves, as mutate(['reference-picker' |
// ['reference-resolve', uri]]).

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// w1SnipState is the snippet the open dialog acts on, kept from when it
// opened so the dialog outlives the inspector re-resolving.
type w1SnipState struct {
	renamePres, delPres presence
	renameWas, delWas   bool
	id, uri, title      string
}

// w1SnipDialogs builds both dialogs; st.renaming / st.confirmDel open them.
func (a *App) w1SnipDialogs(c *ui.Context, p *theme.Palette, s *artState) {
	st, w := &s.ment, &a.w1().snip
	r := st.resolved
	opening := (st.renaming && !w.renameWas) || (st.confirmDel && !w.delWas)
	if opening && r != nil && r.Kind == "snippet" {
		w.id, w.uri, w.title = r.ID, st.resURI, r.Title
	}
	w.renameWas, w.delWas = st.renaming, st.confirmDel
	if (st.renaming || st.confirmDel) && w.id == "" {
		st.renaming, st.confirmDel = false, false
	}
	busy := st.busy

	g3Dialog(c, p, "w1-snip-rename", &w.renamePres, st.renaming, func() {
		if !busy {
			st.renaming = false
		}
	}, func() {
		g3DialogHeader(c, p, i18n.T("references.renameSnippet.title", "Rename snippet"))
		ui.Column(c).Padding(3.25, 16.25).Gap(4.875).Children(func() {
			ui.Text(c, i18n.T("references.snippetDialog.nameLabel", "Name")).FontSize(textXs).LineHeight(lhXs).FontWeight(500).TextColor(p.MutedForeground)
			if n := []rune(st.renameText); len(n) > 80 { // maxLength={80}
				st.renameText = string(n[:80])
			}
			in := g5Input(c.Key("w1-snip-in"), p, &st.renameText, i18n.T("references.renameSnippet.placeholder", "Leave empty to use a text preview"))
			if w.renamePres.entering {
				in.Focus()
			}
			if in.Submitted() && !busy {
				a.w1SnipRename(s)
			}
			ui.Text(c, i18n.T("references.renameSnippet.hint", "This changes only the name, not the original text, source, or existing references.")).
				FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).FillWidth()
		})
		g3DialogFooter(c, func() {
			if g3Button(c.Key("cancel"), p, false, i18n.T("common.cancel", "Cancel"), busy).Clicked() {
				st.renaming = false
			}
			if w1BusyButton(c.Key("save"), p, false, i18n.T("common.save", "Save"), busy).Clicked() {
				a.w1SnipRename(s)
			}
		})
	})

	g3AlertDialog(c, p, "w1-snip-del", &w.delPres, st.confirmDel, func() {
		if !busy {
			st.confirmDel = false
		}
	},
		i18n.T("references.deleteSnippet.title", "Delete this snippet?"),
		i18n.T("references.deleteSnippet.description", "“{{title}}” is removed for good; references to it in sent messages stop resolving.", "title", w.title),
		func() {
			cancel := ui.ButtonBase(c.Key("cancel")).Height(swControlH).Padding(0, 13).Radius(12.125).Justify(ui.Center).AlignItems(ui.Center).
				Label(i18n.T("common.cancel", "Cancel")).Disabled(busy)
			polDenBtn(cancel, swControlH, false)
			g3OutlineLook(cancel, p, false, busy)
			cancel.Children(func() {
				ui.Text(c, i18n.T("common.cancel", "Cancel")).FontSize(textSm).FontWeight(500).LineHeight(lhSm).
					TextColor(g3OutlineFg(cancel, p, false, busy)).MaxLines(1)
			})
			if cancel.Clicked() {
				st.confirmDel = false
			}
			if w1BusyButton(c.Key("delete"), p, true, i18n.T("references.deleteSnippet.confirm", "Delete"), busy).Clicked() {
				a.w1SnipDelete(s)
			}
		})
}

// w1BusyButton is the dialogs' action (mgBtn): primary (Save) or danger
// (Delete), a spinner before the label while busy (disabled).
func w1BusyButton(c *ui.Context, p *theme.Palette, destructive bool, label string, busy bool) ui.Element {
	v := btnPrimary
	if destructive {
		v = btnDanger
	}
	var icon *ui.SVG
	if busy {
		icon = polLoader2
	}
	return mgBtn(c, p, btnOpt{V: v, Icon: icon, Spin: busy, Label: label, Disabled: busy})
}

// w1SnipRename is handleRename.
func (a *App) w1SnipRename(s *artState) {
	st, w := &s.ment, &a.w1().snip
	if a.client == nil || st.busy || w.id == "" {
		return
	}
	st.busy, st.err = true, ""
	id, uri, th, title := w.id, w.uri, s.threadID, strings.TrimSpace(st.renameText)
	cl := a.client
	go func() {
		err := cl.ArtRefRenameSnippet(a.ctx, id, title)
		var fresh *api.ArtResolvedRef
		if err == nil {
			fresh, err = cl.ArtRefResolve(a.ctx, uri, th, true)
		}
		a.update(func() {
			st.busy = false
			if err != nil {
				st.err = err.Error()
				a.showError(err.Error())
				return
			}
			if st.resURI == uri {
				st.resolved = fresh
			}
			next := append([]artMentionTab(nil), st.tabs...)
			for i := range next {
				if next[i].tok.URI == uri {
					next[i].tok.Label = fresh.Title
				}
			}
			if st.ephemeral != nil && st.ephemeral.URI == uri {
				e := *st.ephemeral
				e.Label = fresh.Title
				st.ephemeral = &e
			}
			st.setTabs(s, next)
			a.w1RefRevalidate(uri)
			st.renaming = false
		})
	}()
}

// w1SnipDelete is handleDelete.
func (a *App) w1SnipDelete(s *artState) {
	st, w := &s.ment, &a.w1().snip
	if a.client == nil || st.busy || w.id == "" {
		return
	}
	st.busy = true
	id, uri, title := w.id, w.uri, w.title
	cl := a.client
	go func() {
		err := cl.ArtRefDeleteSnippet(a.ctx, id)
		a.update(func() {
			st.busy = false
			if err != nil {
				st.err = err.Error()
				a.showError(err.Error())
				return
			}
			if st.ephemeral != nil && st.ephemeral.URI == uri {
				st.ephemeral = nil
			}
			var next []artMentionTab
			for _, o := range st.tabs {
				if o.tok.URI != uri {
					next = append(next, o)
				}
			}
			st.setTabs(s, next)
			a.w1RefRevalidate(uri)
			st.confirmDel = false
			a.showSuccess(i18n.T("references.deleteSnippet.deleted", "Snippet deleted"), title)
		})
	}()
}

// w1RefRevalidate is mutate(['reference-picker', …] | ['reference-resolve',
// uri], {revalidate: true}): the picker searches again, and a chip's cached
// resolve of uri refetches (keeping the old answer until the new lands).
func (a *App) w1RefRevalidate(uri string) {
	rs := a.cmpRefS()
	rs.cache = map[string]*cmpRefRes{}
	rs.skey = ""
	s := a.srcS()
	r := s.resolved[uri]
	if r == nil || a.client == nil {
		return
	}
	cl, th := a.client, a.current
	go func() {
		res, err := cl.ArtRefResolve(a.ctx, uri, th, false)
		a.update(func() {
			if err == nil {
				r.r = res
			}
			s.gen++
		})
	}()
}
