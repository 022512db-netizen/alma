package app

import (
	"math"
	"sort"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// PluginStatusBarInline (components/PluginStatusBar.tsx), rendered in the
// composer's tools row after the ContextGauge as Chat.tsx's
// composerToolsExtras does, and PluginNotificationListener.
//
// FEED: alma-server's /ws/plugins host channel (br_pl_channel.go,
// server-patches/plugins-channel.patch) calls qwPlSetStatusBar and
// qwPlNotify; against a server without the patch nothing does.

// qwPlStatusItem is StatusBarItemState.
type qwPlStatusItem struct {
	ID        string
	PluginID  string
	Text      string
	Tooltip   string
	Command   string
	Alignment string // "left" | "right"
	Priority  int
	Visible   bool
}

var (
	qwPlItems []qwPlStatusItem
	qwPlTips  = map[string]*cvTip{}
)

// qwPlSetStatusBar is usePluginStatusBar's setItems(event.items): the
// manager's visible items, already ordered (it sorts left-before-right,
// priority descending); this keeps that order for a feed that does not.
// Call on the UI thread, through a.update so the window redraws.
func qwPlSetStatusBar(items []qwPlStatusItem) {
	var out []qwPlStatusItem
	for _, it := range items {
		if it.Visible {
			out = append(out, it)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		li, lj := out[i].Alignment != "right", out[j].Alignment != "right"
		if li != lj {
			return li
		}
		return out[i].Priority > out[j].Priority
	})
	qwPlItems = out
}

// qwPlExecuteCommand is window.pluginStatusBar.executeCommand.
// POST /api/plugins/statusbar/execute (br_pl_channel.go).
func (a *App) qwPlExecuteCommand(pluginID, command string) { a.brPlExecute(pluginID, command) }

// qwPlStatusBar is PluginStatusBarInline: flex items-center gap-1
// text-[11px] select-none; nothing when there are no items.
func (a *App) qwPlStatusBar(c *ui.Context, p *theme.Palette) {
	if len(qwPlItems) == 0 {
		return
	}
	ui.Row(c.Key("qw-pl-status")).AlignItems(ui.Center).Gap(3.25).Children(func() {
		for _, it := range qwPlItems {
			a.qwPlStatusItem(c, p, it)
		}
	})
}

// qwPlStatusItem is StatusBarItem: px-1.5 py-0.5 text-muted-foreground/60
// hover:text-muted-foreground transition-colors whitespace-nowrap
// cursor-default, with a side="top" max-w-xs whitespace-pre-wrap text-xs
// tooltip.
func (a *App) qwPlStatusItem(c *ui.Context, p *theme.Palette, it qwPlStatusItem) {
	span := ui.Box(c.Key(it.ID)).Padding(1.625, 4.875)
	fg := p.MutedForeground.Alpha(0.6)
	if span.Hovered() {
		fg = p.MutedForeground
	}
	if it.Command != "" && span.Clicked() {
		a.qwPlExecuteCommand(it.PluginID, it.Command)
	}
	span.Children(func() {
		tx := ui.Text(c, it.Text).FontSize(11).LineHeight(1.5).NoWrap()
		tx.TextColor(fadeColor(tx, "fg", fg, hoverDuration))
	})
	if it.Tooltip == "" {
		return
	}
	t := qwPlTips[it.ID]
	if t == nil {
		t = &cvTip{}
		qwPlTips[it.ID] = t
	}
	t.hover(c, span.Hovered(), cvTipDelay)
	if !t.pres.shown(t.open) {
		return
	}
	ui.Overlay(c, func() {
		// TooltipContent side top, sideOffset 6, slide-in-from-bottom-2.
		tip := ui.Row(c.Key("qw-pl-tip-"+it.ID)).AttachTo(span, ui.AnchorTop, ui.AnchorBottom).Margin(0, 0, 6, 0).
			Padding(4.875, 9.75).Radius(radiusMd).Background(p.Popover).Border(1, p.Border).MaxWidth(260).
			Shadow(0, 4, 6, -1, ui.RGBA(0, 0, 0, 0.1)).Shadow(0, 2, 4, -2, ui.RGBA(0, 0, 0, 0.1)).PassThrough()
		t.pres.radix(tip, t.open, 0, slide, 0.5, 1)
		tip.Children(func() {
			ui.Text(c, it.Tooltip).FontSize(textXs).LineHeight(lhXs).TextColor(p.PopoverForeground)
		})
	})
}

// qwPlNotify is PluginNotificationListener: a sonner toast of the type,
// for duration (0 stays until closed, unset is 5s).
func (a *App) qwPlNotify(message, kind string, duration *time.Duration) {
	if a.w7PlNotifySettings(message, kind, duration) { // w7_plugin_ui.go: the focused Settings window
		return
	}
	a.pushToast(szPlToastKind(kind), message, "") // sz_pl.go
	switch {
	case duration == nil:
		a.toasts[0].left = 5 * time.Second
	case *duration == 0:
		a.toasts[0].left = time.Duration(math.MaxInt64 / 2)
	default:
		a.toasts[0].left = *duration
	}
}
