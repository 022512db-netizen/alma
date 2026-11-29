package app

import (
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The MCP page's dialogs: MCPInstallDialog, MCPAddServerDialog,
// MCPServerEditDialog (the custom Dialog with a muted header band and
// footer), the delete AlertDialog and MCPResourceViewer.

// mcDlgHead is the dialogs' header: bg-muted/50 px-6 py-5 border-b, the
// 48px primary/10 tile with Server 24, then the text column.
func mcDlgHead(c *ui.Context, p *theme.Palette, title string, badge func(), body func()) {
	fg, _, _ := plDlgColors(p)
	ui.Row(c).Padding(sgStep16, sgStep20).Background(p.Muted.Alpha(0.5)).BorderWidth(0, 0, 1, 0).BorderColor(p.Border).
		Gap(sgStep12).AlignItems(ui.Start).Shrink(0).Children(func() {
		ui.Box(c).Size(39, 39).Radius(swCardRadius).Background(p.Primary.Alpha(0.1)).Center().Shrink(0).Children(func() {
			ui.Icon(c, siMCServer).Size(24, 24).TextColor(p.Primary)
		})
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			ui.Row(c).Gap(sgStep6).AlignItems(ui.Center).Wrap().Children(func() {
				g4Text(c, title, swTitleSize, swTitleLH, 600, fg).MaxLines(1).Ellipsis("…").Shrink(1).MinWidth(0)
				if badge != nil {
					badge()
				}
			})
			body()
		})
	})
}

// mcDlgBody is the scrolling px-6 py-4 space-y-5 body.
func mcDlgBody(c *ui.Context, key string, fn func()) {
	ui.Scroll(c.Key(key)).Grow(1).Shrink(1).MinHeight(0).Children(func() {
		ui.Column(c).Padding(sgStep12, sgStep20).Gap(sgStep16).Children(fn)
	})
}

// mcDlgFoot is DialogFooter px-6 py-4 border-t bg-muted/30.
func mcDlgFoot(c *ui.Context, p *theme.Palette, fn func()) {
	ui.Row(c).Padding(sgStep12, sgStep20).BorderWidth(1, 0, 0, 0).BorderColor(p.Border).Background(p.Muted.Alpha(0.3)).
		Justify(ui.End).Gap(sgStep6).Shrink(0).Children(fn)
}

// mcErrRow is the dialogs' error line: text-destructive text-sm
// bg-destructive/10 rounded-lg px-3 py-2, AlertCircle 16.
func mcErrRow(c *ui.Context, p *theme.Palette, msg string) {
	ui.Row(c).Padding(sgStep6, sgStep10).Radius(8.125).Background(p.Destructive.Alpha(0.1)).Gap(sgStep6).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, siMCCircleAlert).Size(16, 16).TextColor(p.Destructive).Shrink(0)
		g4Sm(c, msg, p.Destructive).Shrink(1).MinWidth(0)
	})
}

// mcSection is a "flex items-center gap-2 text-sm font-medium
// text-muted-foreground" heading over a pl-5 border-l-2 field block.
func mcSection(c *ui.Context, p *theme.Palette, icon *ui.SVG, title string, fields func()) {
	ui.Column(c).Gap(sgStep12).Children(func() {
		ui.Row(c).Gap(sgStep6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icon).Size(14, 14).TextColor(p.MutedForeground)
			g4Text(c, title, textSm, 16.25, 500, p.MutedForeground)
		})
		ui.Column(c).Padding(0, 0, 0, sgStep16).BorderWidth(0, 0, 0, 2).BorderColor(p.Muted).Gap(sgStep10).Children(fields)
	})
}

// mcLabel is a text-xs Label: required ones in the foreground with a red
// asterisk, others muted.
func mcLabel(c *ui.Context, p *theme.Palette, s string, required bool) {
	if required {
		fg, _, _ := plDlgColors(p)
		ui.RichText(c,
			ui.Span{Text: s + " ", Size: textXs, Weight: 500, Color: fg},
			ui.Span{Text: "*", Size: textXs, Weight: 500, Color: p.Destructive},
		).FontSize(textXs).LineHeight(13 / textXs).TextColor(fg)
		return
	}
	g4Text(c, s, textXs, 13, 500, p.MutedForeground)
}

func mcHint(c *ui.Context, p *theme.Palette, s string) {
	g4Text(c, s, 11, 15.4, 0, p.MutedForeground)
}

// mcField is a space-y-1.5 Label / control / hint group.
func mcField(c *ui.Context, p *theme.Palette, label string, required bool, hint string, ctl func()) {
	ui.Column(c).Children(func() {
		mcLabel(c, p, label, required)
		ui.Column(c).Margin(sgStep10, 0, 0, 0).Children(ctl)
		if hint != "" {
			ui.Column(c).Margin(sgStep4, 0, 0, 0).Children(func() { mcHint(c, p, hint) })
		}
	})
}

func mcMonoInput(c *ui.Context, p *theme.Palette, v *string, ph string) ui.Element {
	return plDlgInput(c, p, v, ph, swControlH).Font(theme.FontMono)
}

func mcMonoArea(c *ui.Context, p *theme.Palette, v *string, ph string) ui.Element {
	fg, _, _ := plDlgColors(p)
	return g4Area(c, p, v, ph).MinHeight(72).Radius(6.125).TextColor(fg).Font(theme.FontMono).PlaceholderColor(p.MutedForeground)
}

// mcToggle is one of a pair of flex-1 default / outline buttons.
func mcToggle(c *ui.Context, p *theme.Palette, label string, icon *ui.SVG, on bool, h, fs float32) bool {
	v := g4Outline
	if on {
		v = g4Primary
	}
	o := g4B{v: v, sm: true, label: label, h: h, fs: fs, px: 9.75}
	if icon != nil {
		o.icon, o.gap = icon, 13
	}
	return g4Btn(c, p, o).Grow(1).Basis(0).Clicked()
}

func (a *App) mcDialogs(c *ui.Context, p *theme.Palette, st *mcState) {
	T := g4T
	fg, _, _ := plDlgColors(p)

	// ---- Install ----
	st.inst.maxH = 0.85
	a.g4Modal(c, p, "mc-install", &st.inst, false, func(panel ui.Element) {
		s := st.instS
		m := st.mcMethod()
		var verified func()
		if s.Verified {
			verified = func() { mcBadge(c, mcSecondary(p, T("settings.mcp.verified", "Verified"), siMCCircleCheck, 10)) }
		}
		mcDlgHead(c, p, s.Name, verified, func() {
			g4Sm(c, T("settings.mcp.by", "by")+" "+s.Author, p.MutedForeground).Margin(sgStep2, 0, 0, 0)
			if s.Description != "" {
				g4Sm(c, s.Description, p.MutedForeground).MaxLines(2).Ellipsis("…").Margin(sgStep6, 0, 0, 0)
			}
			if s.URL != "" {
				ui.Row(c).Margin(sgStep4, 0, 0, 0).Children(func() {
					if g4Btn(c.Key("mc-inst-docs"), p, g4B{v: g4LinkBtn, sm: true, icon: siMCExternalLink, gap: 9.75, fs: textXs,
						label: T("settings.mcp.viewDocs", "View Documentation")}).Clicked() {
						openExternalWeb(s.URL)
					}
				})
			}
		})
		var req, opt []api.MCParam
		if m != nil {
			for _, x := range m.Parameters {
				if x.Required {
					req = append(req, x)
				} else {
					opt = append(opt, x)
				}
			}
		}
		filled := true
		for _, x := range req {
			if strings.TrimSpace(st.instParams[mcParamKey(x)]) == "" {
				filled = false
			}
		}
		valid := m != nil && m.Config != nil && (m.Config.IsStdio() || m.Config.IsRemote())
		params := func(list []api.MCParam) {
			for _, x := range list {
				k := mcParamKey(x)
				ui.Column(c.Key("mc-p-" + k)).Children(func() {
					g4Text(c, x.Name, textXs, 13, 500, p.MutedForeground)
					ph := x.Placeholder
					if ph == "" {
						ph = x.Default
					}
					if ph == "" {
						ph = x.Description
					}
					v := st.instParams[k]
					plDlgInput(c, p, &v, ph, swControlH).Margin(sgStep10, 0, 0, 0)
					st.instParams[k] = v
					if x.Description != "" {
						g4Xs(c, x.Description, p.MutedForeground).Margin(sgStep4, 0, 0, 0)
					}
				})
			}
		}
		mcDlgBody(c, "mc-inst-body", func() {
			if len(s.Installations) > 1 && m != nil {
				ui.Column(c).Children(func() {
					g4Text(c, T("settings.mcp.installationMethod", "Installation Method"), textSm, 16.25, 500, fg)
					var opts []selOpt
					w := float32(0)
					for _, im := range s.Installations {
						opts = append(opts, selOpt{im.Name, im.Name})
					}
					// SelectTrigger is w-fit: sized to the current value.
					w, _ = c.MeasureText(0, ui.Span{Text: m.Name, Size: textSm})
					ui.Row(c).Margin(sgStep10, 0, 0, 0).Children(func() {
						ui.Column(c).Width(w + 9.75*2 + 6.5 + 13 + 2).Children(func() {
							if v, ok := a.sw.sSelect(c, p, "mc-inst-method", m.Name, opts); ok {
								for i, im := range s.Installations {
									if im.Name == v {
										st.instMethod = i
										st.instParams = map[string]string{}
									}
								}
							}
						})
					})
					if m.Description != "" {
						g4Xs(c, m.Description, p.MutedForeground).Margin(sgStep6, 0, 0, 0)
					}
				})
			}
			if m != nil && len(m.Prerequisites) > 0 {
				ui.Column(c).Children(func() {
					g4Text(c, T("settings.mcp.prerequisites", "Prerequisites"), textSm, 16.25, 500, fg)
					ui.Row(c).Margin(sgStep6, 0, 0, 0).Wrap().Gap(sgStep4).Children(func() {
						for _, pr := range m.Prerequisites {
							mcBadge(c, mcB{fg: p.Foreground, border: p.Border, label: pr, mono: true})
						}
					})
				})
			}
			if len(req) > 0 {
				ui.Column(c).Gap(sgStep10).Children(func() {
					g4Text(c, T("settings.mcp.requiredParams", "Required Parameters"), textSm, 16.25, 500, fg)
					params(req)
				})
			}
			if len(opt) > 0 {
				ui.Column(c).Gap(sgStep10).Children(func() {
					g4Text(c, strings.ToUpper(T("settings.mcp.optionalParams", "Optional Parameters")), textXs, 13, 500, p.MutedForeground).LetterSpacing(0.05 * textXs)
					params(opt)
				})
			}
			if st.instErr != "" {
				mcErrRow(c, p, st.instErr)
			}
		})
		mcDlgFoot(c, p, func() {
			if g4Btn(c.Key("mc-inst-cancel"), p, g4B{v: g4Outline, label: T("common.cancel", "Cancel"), disabled: st.instBusy}).Clicked() {
				st.inst.open = false
			}
			ic, lbl := siMCDownload, T("settings.mcp.install", "Install")
			if st.instBusy {
				ic, lbl = siLoaderCircle, T("settings.mcp.installing", "Installing...")
			}
			if g4Btn(c.Key("mc-inst-ok"), p, g4B{v: g4Primary, px: 8.45, icon: ic, spin: st.instBusy, gap: 13, label: lbl,
				disabled: st.instBusy || !valid || !filled}).Clicked() && st.inst.open {
				a.mcInstall(st)
			}
		})
	})

	// ---- Add / Edit ----
	form := func(edit bool) {
		f := &st.form
		mcDlgBody(c, "mc-form-body", func() {
			mcSection(c, p, siMCSettings2, T("settings.mcp.basicInformation", "Basic Information"), func() {
				mcField(c, p, T("settings.mcp.serverName", "Server Name"), true, "", func() {
					plDlgInput(c.Key("mc-f-name"), p, &f.name, T("settings.mcp.serverNamePlaceholder", "My MCP Server"), swControlH)
				})
				mcField(c, p, T("settings.mcp.serverDescription", "Description"), false, "", func() {
					plDlgInput(c.Key("mc-f-desc"), p, &f.desc, T("settings.mcp.serverDescriptionPlaceholder", "Optional description"), swControlH)
				})
			})
			if !edit {
				ui.Column(c).Children(func() {
					g4Text(c, T("settings.mcp.transportType", "Transport Type"), textXs, 13, 500, p.MutedForeground)
					ui.Row(c).Margin(sgStep10, 0, 0, 0).Gap(sgStep6).Children(func() {
						if mcToggle(c.Key("mc-f-stdio"), p, "Stdio", siMCTerminal, !f.remote, swControlH, 0) {
							f.remote = false
						}
						if mcToggle(c.Key("mc-f-remote"), p, "Remote", siMCGlobe, f.remote, swControlH, 0) {
							f.remote = true
						}
					})
				})
			}
			if !f.remote {
				mcSection(c, p, siMCTerminal, T("settings.mcp.commandConfiguration", "Command Configuration"), func() {
					mcField(c, p, T("settings.mcp.command", "Command"), true, T("settings.mcp.commandHint", "The command to start the MCP server"), func() {
						mcMonoInput(c.Key("mc-f-cmd"), p, &f.command, "npx -y @modelcontextprotocol/server-...")
					})
					mcField(c, p, T("settings.mcp.arguments", "Arguments"), false, T("settings.mcp.argumentsHint", "Space-separated arguments for the command"), func() {
						mcMonoInput(c.Key("mc-f-args"), p, &f.args, T("settings.mcp.argumentsPlaceholder", "arg1 arg2 arg3"))
					})
					mcField(c, p, T("settings.mcp.envVars", "Environment Variables"), false, T("settings.mcp.envVarsHint", "One per line in KEY=value format"), func() {
						mcMonoArea(c.Key("mc-f-env"), p, &f.env, "KEY=value\nANOTHER_KEY=another_value")
					})
				})
			} else {
				mcSection(c, p, siMCGlobe, T("settings.mcp.remoteConfiguration", "Remote Configuration"), func() {
					hint := T("settings.mcp.urlHint", "The HTTP endpoint URL for the MCP server")
					if edit {
						hint = T("settings.mcp.endpointUrlDesc", "The HTTP endpoint URL for the MCP server")
					}
					mcField(c, p, "URL", true, hint, func() {
						mcMonoInput(c.Key("mc-f-url"), p, &f.url, "https://api.example.com/mcp/")
					})
					ui.Column(c).Children(func() {
						mcLabel(c, p, T("settings.mcp.remoteTransportType", "Transport Protocol"), false)
						ui.Row(c).Margin(sgStep4, 0, 0, 0).Gap(sgStep6).Children(func() {
							if mcToggle(c.Key("mc-f-http"), p, "Streamable HTTP", nil, f.transport != "sse", 26, textXs) {
								f.transport = "streamable-http"
							}
							if mcToggle(c.Key("mc-f-sse"), p, "SSE", nil, f.transport == "sse", 26, textXs) {
								f.transport = "sse"
							}
						})
						ui.Column(c).Margin(sgStep4, 0, 0, 0).Children(func() {
							mcHint(c, p, T("settings.mcp.remoteTransportHint", "Streamable HTTP is recommended. Use SSE for servers that don't support Streamable HTTP."))
						})
					})
					mcField(c, p, T("settings.mcp.headers", "Headers"), false, T("settings.mcp.headersHint", `HTTP headers in "Key: Value" format, one per line`), func() {
						mcMonoArea(c.Key("mc-f-hdr"), p, &f.headers, "Authorization: Bearer your-token\nContent-Type: application/json")
					})
					if !edit {
						// window.mcpOAuth runs through the server (br_oa_mcp.go); the
						// Authorize row follows the toggle.
						ui.Row(c).Padding(sgStep8).Radius(8.125).Background(p.Muted.Alpha(0.5)).Border(1, p.Border).
							Justify(ui.SpaceBetween).AlignItems(ui.Center).Gap(sgStep6).Children(func() {
							ui.Row(c).Gap(sgStep6).AlignItems(ui.Start).Shrink(1).MinWidth(0).Children(func() {
								ui.Icon(c, siMCShield).Size(14, 14).TextColor(p.Primary).Margin(sgStep2, 0, 0, 0).Shrink(0)
								ui.Column(c).Shrink(1).MinWidth(0).Children(func() {
									g4Text(c, T("settings.mcp.oauth.requiresOAuth", "Requires OAuth"), 11, 15.4, 500, p.Foreground)
									g4Text(c, T("settings.mcp.oauth.requiresOAuthHint", "Enable if the server requires OAuth authorization"), 11, 15.4, 0, p.MutedForeground)
								})
							})
							if sSwitch(c.Key("mc-f-oauth"), p, T("settings.mcp.oauth.requiresOAuth", "Requires OAuth"), f.oauth) {
								f.oauth = !f.oauth
							}
						})
						a.brOaMCPAddRow(c, p, f)
					}
				})
			}
			if f.err != "" {
				mcErrRow(c, p, f.err)
			}
		})
		mcDlgFoot(c, p, func() {
			d := &st.add
			if edit {
				d = &st.edit
			}
			if g4Btn(c.Key("mc-f-cancel"), p, g4B{v: g4Outline, label: T("common.cancel", "Cancel"), disabled: f.saving}).Clicked() {
				d.open = false
			}
			ic, lbl := siMCPlus, T("common.add", "Add")
			if edit {
				ic, lbl = siMCSave, T("common.save", "Save")
			}
			if f.saving {
				ic = siLoaderCircle
			}
			if g4Btn(c.Key("mc-f-ok"), p, g4B{v: g4Primary, px: 8.45, icon: ic, spin: f.saving, gap: 13, label: lbl,
				disabled: f.saving || !f.mcValid()}).Clicked() && d.open {
				a.mcSave(st, edit)
			}
		})
	}
	st.add.maxH = 0.85
	a.g4Modal(c, p, "mc-add", &st.add, false, func(panel ui.Element) {
		mcDlgHead(c, p, T("settings.mcp.addServer", "Add Server"), nil, func() {
			g4Sm(c, T("settings.mcp.addServerDesc", "Add a custom MCP server configuration"), p.MutedForeground).Margin(sgStep2, 0, 0, 0)
			ui.Row(c).Margin(sgStep6, 0, 0, 0).Children(func() {
				if g4Btn(c.Key("mc-clip"), p, g4B{v: g4Outline, sm: true, icon: siMCClipboardPaste, gap: 9.75, fs: textXs,
					label: T("settings.mcp.fromClipboard", "From Clipboard")}).Clicked() {
					st.mcFromClipboard(c.ReadClipboard())
				}
			})
			if st.clipErr != "" {
				g4Xs(c, st.clipErr, p.Destructive).Margin(sgStep4, 0, 0, 0)
			}
		})
		form(false)
	})
	st.edit.maxH = 0.85
	a.g4Modal(c, p, "mc-edit", &st.edit, false, func(panel ui.Element) {
		mcDlgHead(c, p, T("settings.mcp.editServer", "Edit MCP Server"), nil, func() {
			g4Sm(c, T("settings.mcp.editServerDesc", "Modify the server configuration"), p.MutedForeground).Margin(sgStep2, 0, 0, 0)
		})
		form(true)
	})

	// ---- Delete ----
	a.g4Modal(c, p, "mc-delete", &st.del, true, func(panel ui.Element) {
		g4AlertHeader(c, p, T("settings.mcp.deleteConfirmTitle", "Delete MCP Server"), func() {
			g4Sm(c, T("settings.mcp.deleteConfirmDesc", `Are you sure you want to delete "{{name}}"? This action cannot be undone.`,
				"name", st.delS.Name), p.MutedForeground)
		})
		g4AlertFooter(c, func() {
			if g4Btn(c.Key("mc-del-cancel"), p, g4B{v: g4Outline, px: 13, label: T("common.cancel", "Cancel"), disabled: st.deleting}).Clicked() {
				st.del.open = false
			}
			ic := siMCTrash2
			if st.deleting {
				ic = siLoaderCircle
			}
			if g4Btn(c.Key("mc-del-ok"), p, g4B{v: g4Danger, px: 9.75, icon: ic, spin: st.deleting, gap: 13,
				label: T("common.delete", "Delete"), disabled: st.deleting}).Clicked() && st.del.open {
				a.mcDelete(st)
			}
		})
	})

	// ---- Resource viewer ----
	st.res.w, st.res.maxH = 728, 0.8
	a.g4Modal(c, p, "mc-res", &st.res, false, func(panel ui.Element) {
		_, tc, _ := plDlgColors(p)
		ui.Column(c).Padding(sgStep16, sgStep16, sgStep10, sgStep16).Gap(sgStep4).Shrink(0).Children(func() {
			ui.Row(c).Gap(sgStep6).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, siMCFolderOpen).Size(20, 20).TextColor(tc)
				g4Text(c, T("settings.mcp.resources", "MCP Resources"), 13, 13, 500, tc)
			})
			g4Sm(c, T("settings.mcp.resourcesDescription", "Browse and view resources from connected MCP servers"), ui.RGB(107, 114, 128))
		})
		ui.Row(c).Padding(0, sgStep16, sgStep16, sgStep16).Height(500).Gap(sgStep12).Shrink(1).MinHeight(0).Children(func() {
			ui.Column(c).Width((728-32.5-13)/3).FillHeight().Shrink(0).MinHeight(0).BorderWidth(0, 1, 0, 0).BorderColor(p.Border).Padding(0, sgStep12, 0, 0).Children(func() {
				ui.Scroll(c.Key("mc-res-list")).Grow(1).FillWidth().MinHeight(0).Children(func() {
					if !st.resLoaded {
						a2Spinner(c, p, 20, 26)
						return
					}
					if len(st.resources) == 0 {
						ui.Column(c).AlignItems(ui.Center).Padding(sgStep24, 0).Children(func() {
							ui.Icon(c, siMCFile).Size(32, 32).TextColor(p.MutedForeground).Opacity(0.5).Margin(0, 0, sgStep6, 0)
							g4Sm(c, T("settings.mcp.noResources", "No resources available"), p.MutedForeground)
						})
						return
					}
					groups := map[string][]api.MCResource{}
					var names []string
					for _, r := range st.resources {
						if _, ok := groups[r.ServerName]; !ok {
							names = append(names, r.ServerName)
						}
						groups[r.ServerName] = append(groups[r.ServerName], r)
					}
					ui.Column(c).Gap(sgStep12).Children(func() {
						for _, n := range names {
							ui.Column(c.Key("mc-rg-" + n)).Children(func() {
								g4Text(c, n, textSm, 16.25, 500, p.MutedForeground).Margin(0, 0, sgStep6, 0)
								ui.Column(c).Gap(sgStep4).Children(func() {
									for _, r := range groups[n] {
										r := r
										b := ui.ButtonBase(c.Key("mc-r-"+r.ID)).Padding(sgStep4, sgStep6).Radius(3.25).Label(r.Name)
										if st.resSel == r.ID || b.Hovered() {
											b.Background(p.Muted)
										}
										b.Transition(colorFade(hoverDuration))
										b.Children(func() {
											ui.Column(c).FillWidth().AlignItems(ui.Start).Children(func() {
												ui.Row(c).Gap(sgStep6).AlignItems(ui.Center).MinWidth(0).Children(func() {
													ui.Icon(c, siMCFileText).Size(14, 14).TextColor(p.MutedForeground).Shrink(0)
													g4Sm(c, r.Name, fg).MaxLines(1).Ellipsis("…").Shrink(1).MinWidth(0)
												})
												if r.MimeType != "" {
													b := ui.Row(c).Margin(sgStep4, 0, 0, 0).Padding(sgStep2, sgStep8).Radius(999).Border(1, p.Border)
													b.Children(func() { g4Text(c, r.MimeType, 10, 13, 600, p.Foreground).MaxLines(1) })
												}
											})
										})
										if b.Clicked() {
											a.mcSelectResource(st, r)
										}
									}
								})
							})
						}
					})
				})
			})
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).FillHeight().MinHeight(0).Children(func() {
				a.mcResourceContent(c, p, st)
			})
		})
	})
}

func (a *App) mcResourceContent(c *ui.Context, p *theme.Palette, st *mcState) {
	T := g4T
	fg, _, _ := plDlgColors(p)
	var r *api.MCResource
	for i := range st.resources {
		if st.resources[i].ID == st.resSel {
			r = &st.resources[i]
		}
	}
	center := func(fn func()) {
		ui.Column(c).Grow(1).AlignItems(ui.Center).Justify(ui.Center).Children(fn)
	}
	switch {
	case r == nil:
		center(func() {
			ui.Icon(c, siMCEye).Size(32, 32).TextColor(p.MutedForeground).Opacity(0.5).Margin(0, 0, sgStep6, 0)
			g4Sm(c, T("settings.mcp.selectResource", "Select a resource to view"), p.MutedForeground)
		})
		return
	case st.resLoading:
		center(func() {
			ic := ui.Icon(c, siLoaderCircle).Size(19.5, 19.5).TextColor(p.MutedForeground)
			g4Spin(ic, ic)
		})
		return
	case st.resErr != "":
		center(func() { g4Sm(c, st.resErr, p.Destructive) })
		return
	case st.resContent == nil:
		return
	}
	ct := st.resContent
	ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.Center).Padding(0, 0, sgStep6, 0).Margin(0, 0, sgStep6, 0).
		BorderWidth(0, 0, 1, 0).BorderColor(p.Border).Shrink(0).Children(func() {
		ui.Column(c).Shrink(1).MinWidth(0).Children(func() {
			g4Text(c, r.Name, 13, 19.5, 500, fg)
			if r.Description != "" {
				g4Xs(c, r.Description, p.MutedForeground)
			}
		})
		if ct.Text != nil {
			copied := time.Since(st.resCopied) < 2*time.Second
			ic, lbl := siMCCopy, T("common.copy", "Copy")
			if copied {
				ic, lbl = siMCCheck, T("common.copied", "Copied")
				c.After(2*time.Second - time.Since(st.resCopied))
			}
			if g4Btn(c.Key("mc-res-copy"), p, g4B{v: g4Ghost, sm: true, icon: ic, iconSize: 14, gap: 3.25, label: lbl}).Clicked() {
				c.WriteClipboard(*ct.Text)
				st.resCopied = time.Now()
			}
		}
	})
	ui.Scroll(c.Key("mc-res-body")).Grow(1).MinHeight(0).Children(func() {
		if ct.Text != nil {
			ui.Box(c).Padding(sgStep10).Radius(3.25).Background(p.Muted).Children(func() {
				ui.Text(c, *ct.Text).Font(theme.FontMono).FontSize(textSm).LineHeight(lhSm).TextColor(fg)
			})
			return
		}
		ui.Column(c).AlignItems(ui.Center).Padding(sgStep24, 0).Children(func() {
			ui.Icon(c, siMCFile).Size(32, 32).TextColor(p.MutedForeground).Opacity(0.5).Margin(0, 0, sgStep6, 0)
			g4Sm(c, T("settings.mcp.binaryContent", "Binary content cannot be displayed"), p.MutedForeground)
			mt := ct.MimeType
			if mt == "" {
				mt = "Unknown type"
			}
			g4Xs(c, mt+" - "+strconv.Itoa(len(ct.Blob))+" bytes (base64)", p.MutedForeground).Margin(sgStep4, 0, 0, 0)
		})
	})
}
