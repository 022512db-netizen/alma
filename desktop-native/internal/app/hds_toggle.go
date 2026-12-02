package app

// SidebarSideToggle: which sidebar the card shows, Alma's threads or the
// agents in herdr. The side follows the route (/agents… is herdr).

import (
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

const hdsThumbDur = 280 * time.Millisecond

var hdsThumbEase = ui.CubicBezier(.32, .72, 0, 1)

type (
	hdsSegScaleKey struct{}
	hdsSegIconKey  struct{}
	hdsBadgeKey    struct{}
)

// hdsThumbAt is where the thumb is now, 0 on Alma to 1 on Herdr. Kept on
// the app, not the element: each sidebar builds its own toggle, and the
// one a switch mounts slides on from where the last one was.
func (a *App) hdsThumbAt(c *ui.Context, agents bool) float32 {
	s := &a.hds
	target := float32(0)
	if agents {
		target = 1
	}
	now := c.Now()
	if !s.thumbInit {
		s.thumbInit, s.thumbSide, s.thumbFrom = true, agents, target
		return target
	}
	cur := func() float32 {
		end := float32(0)
		if s.thumbSide {
			end = 1
		}
		t := float32(now.Sub(s.thumbStart)) / float32(hdsThumbDur)
		if t >= 1 {
			return end
		}
		return s.thumbFrom + (end-s.thumbFrom)*hdsThumbEase(max(t, 0))
	}
	if agents != s.thumbSide {
		s.thumbFrom = cur()
		s.thumbSide = agents
		s.thumbStart = now
	}
	v := cur()
	if v != target {
		c.Invalidate()
	}
	return v
}

// hdsTrackDefault: no capsule track by default, on any system: two quiet
// tabs, the one shown on a soft fill, as Amp's sidebar tabs (the user,
// after Amp: the track and its raised thumb were one box too many).
// Settings > User Interface > Advanced brings the capsule back.
var hdsTrackDefault = false

// hdsTrackOn is ui.sidebarSwitcherTrack (Settings > User Interface >
// Advanced), whether the toggle draws its capsule background.
func (a *App) hdsTrackOn() bool {
	if v := a.settingAt("ui.sidebarSwitcherTrack"); v != nil {
		return truthy(v)
	}
	return hdsTrackDefault
}

// hdsToggle is the toggle under the drag strip; top is the extra top
// padding (the project sidebar's shorter strip).
func (a *App) hdsToggle(c *ui.Context, p *theme.Palette, top float32) {
	r := a.rcRoot() // a remote chat's toggle is this computer's (rc_host.go)
	if r.hds.reg == nil {
		return
	}
	hdsBitmaps()
	agents := herdr.IsAgentsPath(r.cvRoute())
	waiting := 0
	if !agents {
		if sel := r.hdsSelected(); sel.Store != nil {
			act := sel.Activity.State()
			waiting = herdr.AttentionCount(sel.State.Snapshot, &act)
		}
	}
	almaUnread := 0
	if agents {
		almaUnread = r.rcUnread(r.rc.sel)
	}
	thumbAt := r.hdsThumbAt(c, agents)
	ui.Column(c.Key("hds-toggle")).Shrink(0).Padding(top, 8.125, 4.875, 8.125).Children(func() {
		group := ui.Row(c.Key("group")).Padding(2).Radius(10).Label(i18n.T("herdr.toggle.label", "Sidebar"))
		if a.hdsTrackOn() {
			group.Background(p.Foreground.Alpha(0.045)).InsetShadow(0, 0, 0, 1, p.Foreground.Alpha(0.04))
		}
		szTitleTip(c, p, group, offMacKeys(i18n.T("herdr.toggle.shortcut", "Switch sidebar (⌘⇧A)"))) // z6: title=, the system tooltip
		gw := group.LayoutBounds().W
		group.Children(func() {
			// The segments sit over the thumb: absolute children paint
			// above the ones in flow, so they are a layer of their own
			// over a spacer that gives the group its height.
			ui.Box(c.Key("room")).FillWidth().Height(22.75)
			tw := max(gw/2-2, 0)
			thumb := ui.Box(c.Key("thumb")).Absolute().Left(2).Top(2).Bottom(2).Width(tw).Radius(8)
			switch {
			case !a.hdsTrackOn(): // a soft fill, flat
				if p.Dark {
					thumb.Background(ui.RGBA(255, 255, 255, 0.075))
				} else {
					thumb.Background(ui.RGBA(0, 0, 0, 0.055))
				}
			case p.Dark:
				thumb.Background(ui.RGBA(255, 255, 255, 0.09)).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.3)).
					InsetShadow(0, 0.5, 0, 0, ui.RGBA(255, 255, 255, 0.06))
			default:
				thumb.Background(p.Background).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.08)).
					Shadow(0, 0, 0, 0.5, ui.RGBA(0, 0, 0, 0.06))
			}
			thumb.Translate(thumbAt*tw, 0)
			ui.Row(c.Key("segs")).Absolute().Left(2).Top(2).Right(2).Bottom(2).Children(func() {
				a.hdsSegment(c, p, agents, false, "Alma", hdsAlmaIcon(), almaUnread)
				a.hdsSegment(c, p, agents, true, "Herdr", hdsBitmapSource(hdsHerdrBM), waiting)
			})
		})
	})
}

func (a *App) hdsSegment(c *ui.Context, p *theme.Palette, agents, side bool, label string, icon ui.ImageSource, badge int) {
	on := agents == side
	b := ui.ButtonBase(c.Key(label)).Height(22.75).Grow(1).Basis(0).Justify(ui.Center).AlignItems(ui.Center).Gap(7).
		Radius(8).Label(label)
	hovered := b.Hovered()
	if b.Clicked() && !on {
		r := a.rcRoot()
		r.navigate(r.hdsSidePath(side))
	}
	sc := float32(1)
	if b.Pressed() {
		sc = .97
	}
	if sc = b.AnimateWith(hdsSegScaleKey{}, sc, 200*time.Millisecond, twDefault); sc != 1 {
		b.TransformOrigin(.5, .5).Scale(sc, sc)
	}
	fg := p.MutedForeground
	if on || hovered {
		fg = p.Foreground
	}
	fg = b.AnimateColor(fgKey{}, fg, ui.Animation{Duration: 200 * time.Millisecond, Ease: twDefault})
	io := float32(1)
	if !on {
		io = .6
		if hovered {
			io = .9
		}
	}
	io = b.AnimateWith(hdsSegIconKey{}, io, 200*time.Millisecond, twDefault)
	b.Children(func() {
		if icon != nil {
			img := ui.Image(c, icon).Size(18, 18).Fit(ui.Contain).Shrink(0).Margin(-3.25, 0, -3.25, 0)
			if io < 1 {
				img.Opacity(io)
			}
			if !on {
				img.Grayscale()
			}
		}
		lbl := ui.Box(c.Key("label"))
		lw, lh := lbl.LayoutBounds().W, lbl.LayoutBounds().H
		lbl.Children(func() {
			ui.Text(c, label).FontSize(12.5).FontWeight(500).LetterSpacing(-0.0625).LineHeight(1.4).TextColor(fg).NoWrap()
			// The count hangs off the label, outside the layout.
			shown := ui.Local(lbl, hdsBadgeKey{}, func() int { return 0 })
			if badge > 0 {
				*shown = badge
			}
			v := float32(0)
			if badge > 0 {
				v = 1
			}
			bd := ui.Row(c.Key("badge"))
			v = bd.AnimateWith(hdsBadgeKey{}, v, 200*time.Millisecond, twDefault)
			if v <= 0 || *shown == 0 {
				return
			}
			bd.Absolute().Left(lw+4.875).Top((lh-13)/2).MinWidth(13).Height(13).Padding(0, 3.25).Radius(6.5).
				Justify(ui.Center).AlignItems(ui.Center).
				TransformOrigin(.5, .5).Scale(.75+.25*v, .75+.25*v).Opacity(v)
			nc := p.MutedForeground // a count is bare --muted figures (Magpie has no count chips)
			if w3On() {
				bd.Background(p.Foreground.Alpha(0.08))
				nc = p.Foreground.Alpha(0.8)
			}
			bd.Children(func() {
				ui.Text(c, strconv.Itoa(*shown)).FontSize(10).FontWeight(600).LineHeight(1.3).
					TextColor(nc).FontFeatures("tnum").NoWrap()
			})
		})
	})
}
