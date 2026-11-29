package app

import (
	"encoding/base64"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// PeopleSettings.tsx: the header card (search + Add Person), the New
// Person form card, the list of collapsible people rows (details, Edit
// form with avatar upload, Delete) and the delete AlertDialog.

func init() { settingsPages["people"] = (*App).settingsPeople }

type peopleEdit struct {
	name, content                        string
	tg, discordID, discordUser, fs, user string
	orig                                 api.PersonFrontmatter // kept keys (team_member_id)
}

type peopleState struct {
	loaded   bool
	loading  bool
	people   []api.PersonProfile
	search   string
	expanded string
	editing  *peopleEdit
	isNew    bool
	delName  string
	del      g5Alert
	avatars  map[string]ui.ImageSource
	avFetch  map[string]bool
	avFailed map[string]bool
}

func (a *App) peopleFetch(st *peopleState) {
	if st.loading {
		return
	}
	st.loading = true
	go func() {
		list, err := a.client.People(a.ctx)
		a.update(func() {
			st.loading, st.loaded = false, true
			if err == nil {
				st.people = list
				// ?t=Date.now(): avatars are fetched again after each load.
				st.avatars, st.avFetch, st.avFailed = nil, nil, nil
			}
		})
	}()
}

func (a *App) settingsPeople(c *ui.Context, p *theme.Palette) {
	s := &a.sw
	st := pageState[peopleState](s, "people")
	T := i18n.T
	if !st.loaded && !st.loading {
		a.peopleFetch(st)
	}
	var filtered []api.PersonProfile
	q := strings.ToLower(st.search)
	for _, pp := range st.people {
		if strings.Contains(strings.ToLower(pp.Name), q) {
			filtered = append(filtered, pp)
		}
	}

	sgStack(c, func() {
		sCard(c.Key("people-hdr"), p, func() {
			sgIconHead(c, p, siPeopleUsers, T("settings.people.title", "People Profiles"), T("settings.people.description", ""))
			ui.Row(c).Gap(sgInlineX).AlignItems(ui.Start).Children(func() {
				ui.Box(c).Grow(1).MinWidth(0).Children(func() {
					g5Input(c, p, &st.search, T("settings.people.searchPlaceholder", "Search people...")).
						PaddingStart(sgInputIconPad).FillWidth()
					ui.Icon(c, siPeopleSearch).Size(sgInputIcon, sgInputIcon).TextColor(p.MutedForeground).Absolute().Left(sgInputPadX).Top((swControlH - sgInputIcon) / 2).IgnoreInput(true)
				})
				if g5Button(c.Key("add"), p, g5Btn{v: g5Primary, sm: true, icon: siPeoplePlus, iconGap: 3.25}, T("settings.people.addPerson", "Add Person")).Clicked() {
					st.editing = &peopleEdit{}
					st.isNew, st.expanded = true, ""
				}
			})
		})
		if st.isNew && st.editing != nil {
			card := sCard(c.Key("people-new"), p, func() {
				ui.Text(c, T("settings.people.newPerson", "New Person")).FontSize(textSm).FontWeight(500).LineHeight(lhSm).
					TextColor(p.Foreground)
				a.peopleForm(c, p, st, nil)
			})
			card.BorderColor(p.Primary.Alpha(0.3))
		}
		sCard(c.Key("people-list"), p, func() {
			switch {
			case !st.loaded:
				ui.Text(c, T("settings.people.loading", "Loading...")).FontSize(13).LineHeight(czDenLH()).TextColor(p.MutedForeground).
					TextAlign(ui.Center).FillWidth().Padding(sgEmptyPadY, 0)
			case len(filtered) == 0:
				ui.Column(c).AlignItems(ui.Center).Padding(sgEmptyPadY, 0).Children(func() {
					fg := g5Gray300
					if p.Dark {
						fg = g5Gray600
					}
					ui.Icon(c, siPeopleUsers).Size(39, 39).TextColor(fg).Margin(0, 0, sgFieldY, 0)
					msg := T("settings.people.noPeopleYet", "No people profiles yet")
					if st.search != "" {
						msg = T("settings.people.noSearchMatch", "No people match your search")
					}
					ui.Text(c, msg).FontSize(13).LineHeight(czDenLH()).TextColor(p.MutedForeground)
				})
			default:
				ui.Scroll(c.Key("people-scroll")).MaxHeight(600).Children(func() {
					for _, pp := range filtered {
						a.peopleRow(c.Key(pp.Name), p, st, pp)
					}
				})
			}
		})
	})

	if st.delName != "" {
		st.del.open = true
	}
	name := st.delName
	if g5AlertDialog(c, p, &st.del, T("settings.people.deletePersonTitle", "Delete Person"),
		T("settings.people.deletePersonDescription", "", "name", name),
		T("settings.people.cancel", "Cancel"), T("settings.people.delete", "Delete")) {
		a.peopleDelete(st, name)
	}
	if !st.del.open {
		st.delName = ""
	} else {
		st.delName = name
	}
}

// peopleRow is one virtualized row: border rounded-lg overflow-hidden
// mb-2, its toggle button and, expanded, the details or the edit form.
// The slot takes its height from the box in the same layout: a height
// measured in the frame before left an expanded row drawn over the rows
// under it until something else asked for a frame.
func (a *App) peopleRow(c *ui.Context, p *theme.Palette, st *peopleState, pp api.PersonProfile) {
	T := i18n.T
	expanded := st.expanded == pp.Name
	editing := st.editing != nil && !st.isNew && st.editing.name == pp.Name
	slot := ui.Column(c).Padding(0, 0, sgFieldY, 0)
	slot.Children(func() {
		box := ui.Column(c.Key("box")).Radius(swCardRadius).Border(1, p.Border).Clip()
		box.Children(func() {
			btn := ui.ButtonBase(c.Key("toggle")).Gap(sgListItemPad).AlignItems(ui.Center).Padding(sgListItemPad).Label(pp.Name).FillWidth()
			if btn.Hovered() {
				btn.Background(p.Muted.Alpha(0.5))
			}
			btn.Transition(colorFade(hoverDuration)).Children(func() {
				icon := siPeopleChevronRight
				if expanded {
					icon = siPeopleChevronDown
				}
				ui.Icon(c, icon).Size(16, 16).TextColor(p.MutedForeground).Shrink(0)
				a.peopleAvatar(c, p, st, pp)
				ui.Column(c).Grow(1).MinWidth(0).Children(func() {
					ui.Text(c, pp.Name).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground)
					peopleBadges(c, p, pp.Frontmatter)
				})
			})
			if btn.Clicked() {
				if expanded {
					st.expanded = ""
				} else {
					st.expanded = pp.Name
				}
				if editing {
					st.editing = nil
				}
			}
			if !expanded {
				return
			}
			ui.Column(c).Padding(0, sgListItemPad, sgListItemPad, sgListItemPad).Children(func() {
				sgRuleLine(c, p).Margin(0, -sgListItemPad, 0, -sgListItemPad)
				if editing {
					ui.Column(c).Padding(sgListItemPad, 0, 0, 0).Children(func() { a.peopleForm(c, p, st, &pp) })
					return
				}
				ui.Column(c).Padding(sgListItemPad, 0, 0, 0).Gap(sgStackY).Children(func() {
					fm := pp.Frontmatter
					type kv struct{ k, fb, v string }
					var rows []kv
					for _, r := range []kv{
						{"telegramId", "Telegram ID", fm.TelegramID}, {"discordId", "Discord ID", fm.DiscordID},
						{"discordUsername", "Discord Username", fm.DiscordUsername}, {"feishuId", "Feishu ID", fm.FeishuID},
						{"username", "Username", fm.Username},
					} {
						if r.v != "" {
							rows = append(rows, r)
						}
					}
					ui.Grid(c).Columns(2).GapX(sgFieldY).GapY(sgFieldY).Children(func() {
						for _, r := range rows {
							ui.Row(c).AlignItems(ui.Center).Children(func() {
								ui.Text(c, T("settings.people."+r.k, r.fb)+":\u00a0").FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground) // dn: the TSX's {' '} (a trailing space is trimmed)
								ui.Text(c, r.v).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground).Font(theme.FontMono)
							})
						}
					})
					if pp.Content != "" {
						ui.Text(c, pp.Content).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground).
							Padding(sgListItemPad).Radius(swCardRadius).Background(p.Muted.Alpha(0.3)).FillWidth()
					}
					ui.Row(c).Gap(sgInlineX).Children(func() {
						if g5Button(c.Key("edit"), p, g5Btn{v: g5Outline, sm: true}, T("settings.people.edit", "Edit")).Clicked() {
							fm := pp.Frontmatter
							st.editing = &peopleEdit{name: pp.Name, content: pp.Content, tg: fm.TelegramID, discordID: fm.DiscordID,
								discordUser: fm.DiscordUsername, fs: fm.FeishuID, user: fm.Username, orig: fm}
							st.isNew = false
						}
						fg := p.Destructive
						if g5Button(c.Key("delete"), p, g5Btn{v: g5Outline, sm: true, icon: siPeopleTrash2, iconGap: 3.25, fg: &fg},
							T("settings.people.delete", "Delete")).Clicked() {
							st.delName = pp.Name
						}
					})
				})
			})
		})
	})
}

// peopleAvatar is AvatarThumb: a w-9 rounded-full bg-muted circle with
// the avatar, or the name's initial.
func (a *App) peopleAvatar(c *ui.Context, p *theme.Palette, st *peopleState, pp api.PersonProfile) {
	src := st.avatars[pp.Name]
	if pp.HasAvatar && src == nil && !st.avFetch[pp.Name] && !st.avFailed[pp.Name] {
		if st.avFetch == nil {
			st.avFetch = map[string]bool{}
		}
		st.avFetch[pp.Name] = true
		name := pp.Name
		go func() {
			b, err := a.client.PersonAvatar(a.ctx, name)
			var img ui.ImageSource
			if err == nil {
				img, err = ui.DecodeImage(b)
			}
			a.update(func() {
				if err != nil {
					if st.avFailed == nil {
						st.avFailed = map[string]bool{}
					}
					st.avFailed[name] = true
					return
				}
				if st.avatars == nil {
					st.avatars = map[string]ui.ImageSource{}
				}
				st.avatars[name] = img
			})
		}()
	}
	ui.Box(c).Size(29.25, 29.25).Radius(14.625).Background(p.Muted).Clip().Justify(ui.Center).AlignItems(ui.Center).Shrink(0).Children(func() {
		switch {
		case pp.HasAvatar && src != nil:
			ui.Image(c, src).Size(29.25, 29.25).Fit(ui.Cover)
		case pp.HasAvatar && !st.avFailed[pp.Name]:
			// The img is in the DOM while it loads; onError hides it.
		default:
			r, _ := utf8.DecodeRuneInString(pp.Name)
			initial := ""
			if r != utf8.RuneError {
				initial = strings.ToUpper(string(r))
			}
			ui.Text(c, initial).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.MutedForeground)
		}
	})
}

// peopleBadges is PlatformBadgesInline: flex gap-1.5 flex-wrap of px-1.5
// py-0.5 rounded text-[10px] pills, color/10 bg and color/20 border.
func peopleBadges(c *ui.Context, p *theme.Palette, fm api.PersonFrontmatter) {
	type badge struct {
		icon       *ui.SVG
		label      string
		base, text ui.Color
	}
	var bs []badge
	pick := func(light, dark ui.Color) ui.Color {
		if p.Dark {
			return dark
		}
		return light
	}
	if fm.TelegramID != "" {
		bs = append(bs, badge{siPeopleSend, "TG", g5Blue500, pick(g5Blue600, ui.Hex("#51a2ff"))})
	}
	if fm.DiscordID != "" || fm.DiscordUsername != "" {
		bs = append(bs, badge{siPeopleMessageCircle, "Discord", g5Indigo500, pick(ui.Hex("#4f39f6"), ui.Hex("#7c86ff"))})
	}
	if fm.FeishuID != "" {
		bs = append(bs, badge{siPeopleMessageCircle, "Feishu", g5Green500, pick(g5Green600, g5Green400)})
	}
	if fm.Username != "" {
		bs = append(bs, badge{nil, "@" + fm.Username, ui.Hex("#6a7282"), pick(g5Gray600, g5Gray400)})
	}
	if len(bs) == 0 {
		return
	}
	ui.Row(c).Gap(sgBadgeX).Wrap().Children(func() {
		for _, b := range bs {
			ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).Padding(sgChipPadY, sgChipPadX).Radius(3.25).
				Background(b.base.Alpha(0.1)).Border(1, b.base.Alpha(0.2)).Children(func() {
				if b.icon != nil {
					ui.Icon(c, b.icon).Size(10, 10).TextColor(b.text)
				}
				ui.Text(c, b.label).FontSize(10).LineHeight(czDenLH()).TextColor(b.text)
			})
		}
	})
}

// peopleForm is PersonForm; pp is the person being edited (nil when new).
func (a *App) peopleForm(c *ui.Context, p *theme.Palette, st *peopleState, pp *api.PersonProfile) {
	T := i18n.T
	e := st.editing
	isNew := pp == nil
	field := func(labelKey, fb string, v *string, phKey string, disabled bool) {
		ui.Column(c.Key(labelKey)).MinWidth(0).Children(func() {
			ui.Text(c, T("settings.people."+labelKey, fb)).FontSize(textSm).FontWeight(500).LineHeight(lhSm).
				TextColor(p.Foreground).Margin(0, 0, sgFieldY, 0)
			in := g5Input(c, p, v, T("settings.people."+phKey, "")).Font(theme.FontMono)
			if disabled {
				in.Disabled(true) // mygo's Disabled paints it at opacity-50
			}
		})
	}
	ui.Column(c).Gap(sgStackY).Children(func() {
		field("name", "Name", &e.name, "namePlaceholder", !isNew)
		ui.Grid(c).Columns(2).GapX(sgStackY).GapY(sgStackY).Children(func() {
			field("telegramId", "Telegram ID", &e.tg, "telegramIdPlaceholder", false)
			field("discordId", "Discord ID", &e.discordID, "discordIdPlaceholder", false)
			field("discordUsername", "Discord Username", &e.discordUser, "discordUsernamePlaceholder", false)
			field("feishuId", "Feishu ID", &e.fs, "feishuIdPlaceholder", false)
			field("username", "Username", &e.user, "usernamePlaceholder", false)
		})
		ui.Column(c).Children(func() {
			ui.Text(c, T("settings.people.profileContent", "Profile Content")).FontSize(textSm).FontWeight(500).LineHeight(lhSm).
				TextColor(p.Foreground).Margin(0, 0, sgFieldY, 0)
			g5Textarea(c, p, &e.content, T("settings.people.profileContentPlaceholder", ""), 120).Font(theme.FontMono)
		})
		if !isNew {
			ui.Column(c).Children(func() {
				ui.Text(c, T("settings.people.avatar", "Avatar")).FontSize(textSm).FontWeight(500).LineHeight(lhSm).
					TextColor(p.Foreground).Margin(0, 0, sgFieldY, 0)
				ui.Row(c).Gap(sgInlineX).AlignItems(ui.Center).Children(func() {
					// The label's span: inline-flex gap-1.5 px-3 py-1.5
					// rounded-md border text-sm hover:bg-muted.
					up := ui.ButtonBase(c.Key("upload")).Gap(sgIconX).AlignItems(ui.Center).Height(swControlH).Padding(0, sgInputPadX).Radius(swCardRadius).
						Border(1, p.Border).Label(T("settings.people.uploadImage", "Upload Image"))
					if up.Hovered() {
						up.Background(p.Muted)
					}
					up.Transition(colorFade(hoverDuration)).Children(func() {
						ui.Icon(c, siPeopleUpload).Size(14, 14).TextColor(p.Foreground)
						ui.Text(c, T("settings.people.uploadImage", "Upload Image")).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground)
					})
					if up.Clicked() {
						a.peopleUploadAvatar(st, pp.Name)
					}
					if pp.HasAvatar {
						fg := p.Destructive
						if g5Button(c.Key("rm-avatar"), p, g5Btn{v: g5Ghost, sm: true, icon: siPeopleX, iconGap: 3.25, fg: &fg},
							T("settings.people.removeAvatar", "Remove Avatar")).Clicked() {
							name := pp.Name
							go func() {
								_ = a.client.DeletePersonAvatar(a.ctx, name)
								a.update(func() { a.peopleFetch(st) })
							}()
						}
					}
				})
			})
		}
		ui.Row(c).Gap(sgInlineX).Children(func() {
			label := T("settings.people.save", "Save")
			if isNew {
				label = T("settings.people.create", "Create")
			}
			if g5Button(c.Key("save"), p, g5Btn{v: g5Primary, sm: true, disabled: strings.TrimSpace(e.name) == ""}, label).Clicked() {
				a.peopleSave(st)
			}
			if g5Button(c.Key("cancel"), p, g5Btn{v: g5Ghost, sm: true}, T("settings.people.cancel", "Cancel")).Clicked() {
				st.editing = nil
				if isNew {
					st.isNew = false
				}
			}
		})
	})
}

func (a *App) peopleSave(st *peopleState) {
	e := st.editing
	if e == nil || strings.TrimSpace(e.name) == "" {
		return
	}
	ed := *e
	// { ...person.frontmatter, … }: keys the form does not show survive.
	fm := ed.orig
	fm.TelegramID, fm.DiscordID, fm.DiscordUsername, fm.FeishuID, fm.Username = ed.tg, ed.discordID, ed.discordUser, ed.fs, ed.user
	go func() {
		err := a.client.SavePerson(a.ctx, ed.name, ed.content, fm)
		a.update(func() {
			if err != nil {
				return
			}
			st.editing, st.isNew, st.expanded = nil, false, ed.name
			a.peopleFetch(st)
		})
	}()
}

func (a *App) peopleDelete(st *peopleState, name string) {
	go func() {
		err := a.client.DeletePerson(a.ctx, name)
		a.update(func() {
			if err != nil {
				return
			}
			if st.expanded == name {
				st.expanded = ""
			}
			if st.editing != nil && st.editing.name == name {
				st.editing, st.isNew = nil, false
			}
			a.peopleFetch(st)
		})
	}()
}

// peopleUploadAvatar is the hidden accept="image/*" file input: the file
// goes up as a data: URL (FileReader.readAsDataURL).
func (a *App) peopleUploadAvatar(st *peopleState, name string) {
	win := a.sw.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Filters: []mygo.FileFilter{
			{Name: "Images", Extensions: []string{"png", "jpg", "jpeg", "gif", "webp", "bmp", "svg", "avif", "heic"}},
		}})
		if err != nil || len(paths) == 0 {
			return
		}
		b, err := os.ReadFile(paths[0])
		if err != nil {
			return
		}
		mt := mime.TypeByExtension(strings.ToLower(filepath.Ext(paths[0])))
		if mt == "" {
			mt = http.DetectContentType(b)
		}
		data := "data:" + mt + ";base64," + base64.StdEncoding.EncodeToString(b)
		if a.client.UploadPersonAvatar(a.ctx, name, data) == nil {
			a.update(func() { a.peopleFetch(st) })
		}
	}()
}
