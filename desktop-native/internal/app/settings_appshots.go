package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// AppshotsSettings.tsx: the hero, the unsupported notice, and the Hotkey /
// Where it lands / Test it rows, driven by the Appshots service
// (as_service.go) in place of window.appshots.

func init() { settingsPages["appshots"] = (*App).settingsAppshots }

// asState is the page's own state, made fresh each time the Settings
// window opens (the component's mount).
type asState struct {
	mounted  bool
	warming  bool    // warmingDaemon: the prewarm ping is in flight
	pending  *string // the optimistic hotkey while setHotkey runs ("" = none)
	err      string
	errCode  string
	snap     asSnapshot // the last getState
	haveSnap bool
	rearmed  string // the stored hotkey the defensive re-arm last tried
}

// asHotkeys is HOTKEY_OPTIONS.
var asHotkeys = []struct{ value, label, hintKey string }{
	{"DoubleCommand", "⌘ + ⌘", "settings.appshots.hintDoubleCommand"},
	{"DoubleOption", "⌥ + ⌥", "settings.appshots.hintDoubleOption"},
	{"DoubleShift", "⇧ + ⇧", "settings.appshots.hintDoubleShift"},
}

func (a *App) settingsAppshots(c *ui.Context, p *theme.Palette) {
	s := &a.sw
	st := pageState[asState](s, "appshots")
	T := g4T

	stored, _ := s.get("appshots.hotkey").(string)
	target := s.str("appshots.target")
	if target == "" {
		target = "current"
	}
	a.asSettingsMount(st)
	a.asSettingsRearm(st, stored)
	current := st.snap.hotkey
	if st.pending != nil {
		current = *st.pending
	}
	currentLabel, hintKey := T("settings.appshots.none", "None"), ""
	for _, o := range asHotkeys {
		if o.value == current {
			currentLabel, hintKey = n1AsHotkeyLabel(o.value, o.label), o.hintKey
		}
	}
	supported := st.snap.supported
	spin := st.warming || st.pending != nil

	ui.Column(c).Gap(19.5).Children(func() {
		// Hero
		sCard(c, p, func() {
			ui.Box(c).Size(39, 39).Radius(swCardRadius).Background(p.Primary.Alpha(0.1)).Center().Shrink(0).Children(func() {
				ui.Icon(c, siASHCamera).Size(24, 24).TextColor(p.Primary)
			})
			ui.Column(c).Gap(3.25).MinWidth(0).Children(func() {
				g4Text(c, T("settings.appshots.heroTitle", ""), 13, 16.25, 500, p.Foreground)
				g4Rich(c, textSm, 16.25, p.MutedForeground,
					T("settings.appshots.heroDesc1", ""), "**"+T("settings.appshots.heroDescStrong", "")+"**", T("settings.appshots.heroDesc2", ""))
			})
		}).Gap(9.75).AlignItems(ui.Start)

		if !supported {
			sCard(c, p, func() {
				ui.Icon(c, siASShieldAlert).Size(18, 18).TextColor(g4Amber600).Margin(1.625, 0, 0, 0).Shrink(0)
				g4Sm(c, T("settings.appshots.unsupportedNotice", ""), p.MutedForeground)
			}).Gap(9.75).AlignItems(ui.Start).Border(1, g4Amber500.Alpha(0.4)).Background(g4Amber500.Alpha(0.05))
		}

		sCard(c, p, func() {
			row := func(i int, left func(), right func()) {
				r := ui.Row(c).AlignItems(ui.Start).Justify(ui.SpaceBetween).Gap(13).Padding(13)
				if i > 0 {
					r.BorderWidth(1, 0, 0, 0).BorderColor(p.Border)
				}
				r.Children(func() {
					ui.Column(c).Gap(3.25).Grow(1).Shrink(1).MinWidth(0).Children(left)
					right()
				})
			}
			// Hotkey
			row(0, func() {
				g4Text(c, T("settings.appshots.hotkey", "Hotkey"), textSm, 16.25, 500, p.Foreground)
				if hintKey != "" {
					g4Xs(c, T(hintKey, ""), p.MutedForeground)
				} else {
					g4Xs(c, T("settings.appshots.noHotkey", ""), p.MutedForeground)
				}
				if st.warming {
					g4Xs(c, T("settings.appshots.warmingUp", ""), p.MutedForeground)
				}
				if st.err != "" {
					a.asSettingsError(c, p, st)
				}
			}, func() {
				if !supported {
					g4SelectTrigger(c.Key("as-hotkey"), p, currentLabel, spin, true).MinWidth(120)
					return
				}
				opts := make([]selOpt, 0, len(asHotkeys)+1)
				for _, o := range asHotkeys {
					opts = append(opts, selOpt{o.value, n1AsHotkeyLabel(o.value, o.label)})
				}
				opts = append(opts, selOpt{"__none__", T("settings.appshots.none", "None")})
				val := current
				if val == "" {
					val = "__none__"
				}
				ui.Box(c).MinWidth(120).Children(func() {
					if v, ok := a.asHotkeySelect(c, p, val, opts, spin); ok && v != val {
						hk := ""
						if v != "__none__" {
							hk = v
						}
						a.asSettingsSetHotkey(st, hk, target)
					}
				})
			})
			// Where it lands
			row(1, func() {
				g4Text(c, T("settings.appshots.whereItLands", "Where it lands"), textSm, 16.25, 500, p.Foreground)
				g4Rich(c, textXs, 13, p.MutedForeground,
					"**"+T("settings.appshots.currentThread", "Current thread")+"**", T("settings.appshots.whereDesc1", ""),
					"**"+T("settings.appshots.newThread", "New thread")+"**", T("settings.appshots.whereDesc2", ""))
			}, func() {
				ui.Box(c).Width(160).Shrink(0).Children(func() {
					if v, ok := s.sSelect(c, p, "as-target", target, []selOpt{
						{"new", T("settings.appshots.newThread", "New thread")},
						{"current", T("settings.appshots.currentThread", "Current thread")},
					}); ok {
						var hk any
						if stored != "" {
							hk = stored
						}
						s.set("appshots", map[string]any{"hotkey": hk, "target": v})
					}
				})
			})
			// Test it
			row(2, func() {
				g4Text(c, T("settings.appshots.testIt", "Test it"), textSm, 16.25, 500, p.Foreground)
				g4Xs(c, T("settings.appshots.testItDesc", ""), p.MutedForeground)
			}, func() {
				capture := g4Btn(c.Key("as-capture"), p, g4B{v: g4Outline, label: T("settings.appshots.captureNow", "Capture now"), disabled: !supported})
				if capture.Clicked() && supported {
					go func() {
						if err := a.asCaptureNow(); err != nil {
							a.update(func() { st.err, st.errCode = err.Error(), "" })
						}
					}()
				}
			})
		}).Gap(19.5)
	})
}

// g4SelectTrigger is a SelectTrigger drawn alone, for a disabled Select
// (disabled:opacity-50, no list), with the optional Loader2 12
// opacity-60 spinner before the value.
func g4SelectTrigger(c *ui.Context, p *theme.Palette, label string, spin, disabled bool) ui.Element {
	trig := ui.ButtonBase(c).Height(swControlH).Padding(6.5, 9.75).Radius(swCardRadius).
		Border(1, p.Input).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(6.5).Label(label).Disabled(disabled).
		Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.05))
	// disabled:opacity-50 is mygo's Disabled (paint.go halves it).
	if p.Dark {
		trig.Background(p.Input.Alpha(0.3))
	}
	trig.Children(func() {
		ui.Row(c).Gap(4.875).AlignItems(ui.Center).Children(func() {
			if spin {
				g4Spin(trig, ui.Icon(c, siLoaderCircle).Size(9.75, 9.75).TextColor(p.Foreground).Opacity(0.6))
			}
			ui.Text(c, label).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground).MaxLines(1)
		})
		ui.Icon(c, siChevronDown).Size(13, 13).TextColor(p.MutedForeground).Opacity(0.5)
	})
	return trig
}
