package app

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

const (
	msgDetailW     = 240 * .8125 // w-[240px]
	msgDetailGap   = 10 * .8125  // computeUsagePopoverPosition's gap
	msgDetailEdge  = 12 * .8125  // its window margin
	msgDetailHide  = 80 * time.Millisecond
	msgDetailTitle = 11 * .8125 // text-[11px]
)

// msgUsageStats is metadata.usage.
type msgUsageStats struct {
	InputTokens           *float64 `json:"inputTokens"`
	OutputTokens          *float64 `json:"outputTokens"`
	CachedInputTokens     *float64 `json:"cachedInputTokens"`
	CacheWriteInputTokens *float64 `json:"cacheWriteInputTokens"`
	TotalTokens           *float64 `json:"totalTokens"`
	TimeToFirstTokenMs    *float64 `json:"timeToFirstTokenMs"`
	TokensPerSecond       *float64 `json:"tokensPerSecond"`
}

type msgDetailRow struct{ label, value string }

// msgUsageRows is usageRows: the rows that have a value.
func msgUsageRows(m *api.Message) []msgDetailRow {
	var u msgUsageStats
	if !msgMeta(m, "usage", &u) {
		return nil
	}
	ok := func(v *float64) bool { return v != nil && !math.IsNaN(*v) && *v >= 0 }
	tokens := func(v *float64) string {
		if !ok(v) {
			return ""
		}
		return msgThousands(int(*v))
	}
	var rows []msgDetailRow
	add := func(key, fallback, v string) {
		if v != "" {
			rows = append(rows, msgDetailRow{i18n.T("chat.messageMenu."+key, fallback), v})
		}
	}
	add("inputTokens", "Input tokens", tokens(u.InputTokens))
	add("outputTokens", "Output tokens", tokens(u.OutputTokens))
	add("cacheRead", "Cache read", tokens(u.CachedInputTokens))
	if ok(u.CachedInputTokens) && ok(u.InputTokens) && *u.InputTokens > 0 {
		add("cacheHitRate", "Cache hit rate", fmt.Sprintf("%.1f%%", *u.CachedInputTokens / *u.InputTokens * 100))
	}
	add("cacheWrite", "Cache write", tokens(u.CacheWriteInputTokens))
	add("totalTokens", "Total tokens", tokens(u.TotalTokens))
	if ok(u.TimeToFirstTokenMs) {
		add("timeToFirstToken", "Time to first token", msgFormatDuration(math.Round(*u.TimeToFirstTokenMs)))
	}
	if v := u.TokensPerSecond; v != nil && !math.IsNaN(*v) && *v > 0 {
		f := "%.2f"
		if *v >= 10 {
			f = "%.1f"
		}
		add("tokensPerSecond", "Tokens / second", fmt.Sprintf(f, *v))
	}
	return rows
}

// msgFormatDuration is ChatMessageCard's formatDuration.
func msgFormatDuration(ms float64) string {
	if ms >= 1000 {
		s := ms / 1000
		if s >= 10 {
			return fmt.Sprintf("%d s", int(math.Round(s)))
		}
		return fmt.Sprintf("%.1f s", s)
	}
	return fmt.Sprintf("%d ms", int(ms))
}

// msgMemoryItem is a memory in the message's metadata.
type msgMemoryItem struct {
	ID      string `json:"id"`
	Content string `json:"content"`
}

func msgMemories(m *api.Message, key string) []msgMemoryItem {
	var v []msgMemoryItem
	msgMeta(m, key, &v)
	out := v[:0]
	for _, it := range v {
		if strings.TrimSpace(it.Content) != "" {
			out = append(out, it)
		}
	}
	return out
}

func msgStrings(m *api.Message, key string) []string {
	var v []string
	msgMeta(m, key, &v)
	return v
}

// msgMenuDetailBuild is the Usage / Context row's hover: the popover
// shows while the row or the popover is under the pointer, and hides
// 80ms after both are left.
func (a *App) msgMenuDetailBuild(c *ui.Context, p *theme.Palette, m *api.Message, kind string, item ui.Element) {
	st := a.msgChrome()
	now := c.Now()
	if item.Hovered() {
		if st.detailKind != kind || st.detailMsg != m.ID {
			st.detailH = 0
		}
		st.detailKind, st.detailMsg, st.detailHideAt = kind, m.ID, time.Time{}
	}
	if st.detailKind != kind || st.detailMsg != m.ID {
		return
	}
	var rows []msgDetailRow
	if kind == "usage" {
		if rows = msgUsageRows(m); len(rows) == 0 {
			return
		}
	}
	ww, wh := c.Size()
	r := item.Bounds()
	w := min(float32(msgDetailW), ww-2*msgDetailEdge)
	// The assistant's popover goes right of the menu, else left.
	left := r.X + r.W + msgDetailGap
	if m.Role() == "user" || left+w > ww-msgDetailEdge {
		if l := r.X - msgDetailGap - w; l >= msgDetailEdge || m.Role() == "user" {
			left = l
		}
	}
	left = min(max(left, msgDetailEdge), max(msgDetailEdge, ww-w-msgDetailEdge))
	h := st.detailH
	top := r.Y + r.H/2 - h/2
	top = min(max(top, msgDetailEdge), max(msgDetailEdge, wh-h-msgDetailEdge))
	hovered := false
	ui.Overlay(c, func() {
		box := ui.Column(c.Key("msg-detail-"+kind)).Absolute().Left(left).Top(top).Width(w).MaxHeight(wh-24*.8125).
			Radius(radiusXl).Border(1, p.Border).Background(p.Popover.Alpha(.95)).Clip().
			Shadow(0, 4, 6, -1, ui.RGBA(0, 0, 0, 0.1)).Shadow(0, 2, 4, -2, ui.RGBA(0, 0, 0, 0.1))
		if h == 0 {
			box.Opacity(0) // measured first, as the DOM measures before it paints
			c.Invalidate()
		}
		if b := box.LayoutBounds(); b.H > 0 {
			st.detailH = b.H
		}
		hovered = box.Hovered()
		box.Children(func() {
			ui.Scroll(c.Key("scroll")).Shrink(1).MinHeight(0).Children(func() {
				if kind == "usage" {
					a.msgUsageBody(c, p, rows)
				} else {
					a.msgContextBody(c, p, m)
				}
			})
		})
	})
	if item.Hovered() || hovered {
		st.detailHideAt = time.Time{}
		return
	}
	if st.detailHideAt.IsZero() {
		st.detailHideAt = now.Add(msgDetailHide)
	}
	if left := st.detailHideAt.Sub(now); left > 0 {
		c.After(left)
		return
	}
	st.detailKind, st.detailMsg, st.detailHideAt = "", "", time.Time{}
	c.Invalidate()
}

// msgDetailHeading is the popovers' text-[11px] font-semibold uppercase
// tracking-wide muted title.
func msgDetailHeading(c *ui.Context, p *theme.Palette, s string) {
	ui.Text(c, strings.ToUpper(s)).FontSize(msgDetailTitle).LineHeight(1.5).FontWeight(600).
		LetterSpacing(.025 * msgDetailTitle).TextColor(p.MutedForeground)
}

// msgUsageBody is the usage popover: px-4 py-3, the title, then mt-2 a
// gap-2 column of text-sm rows, a muted label and a mono value.
func (a *App) msgUsageBody(c *ui.Context, p *theme.Palette, rows []msgDetailRow) {
	ui.Column(c).Padding(9.75, 13).Children(func() {
		msgDetailHeading(c, p, i18n.T("chat.messageMenu.usage", "Usage"))
		ui.Column(c).Margin(6.5, 0, 0, 0).Gap(6.5).Children(func() {
			for _, r := range rows {
				ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.Center).Gap(9.75).Children(func() {
					ui.Text(c, r.label).FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground).MaxLines(1)
					ui.Text(c, r.value).Font(theme.FontMono).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground).MaxLines(1).Shrink(0)
				})
			}
		})
	})
}

// msgContextBody is the context popover: the retrieved memories, the
// selected tools and skills, each a px-4 py-3 section, divide-border/70.
func (a *App) msgContextBody(c *ui.Context, p *theme.Palette, m *api.Message) {
	mems := msgMemories(m, "usedMemories")
	tools := msgStrings(m, "autoSelectedTools")
	skills := msgStrings(m, "autoSelectedSkillNames")
	if len(skills) == 0 {
		skills = msgStrings(m, "autoSelectedSkills")
	}
	first := true
	section := func(title string, fn func()) {
		sec := ui.Column(c).Padding(9.75, 13)
		if !first {
			sec.BorderWidth(1, 0, 0, 0).BorderColor(p.Border.Alpha(.7))
		}
		first = false
		sec.Children(func() {
			msgDetailHeading(c, p, title)
			fn()
		})
	}
	item := func(s string, lines int) {
		ui.Text(c, s).FontSize(textXs).LineHeight(1.5).TextColor(p.Foreground.Alpha(.75)).MaxLines(lines)
	}
	if len(mems) > 0 {
		section(i18n.T("chat.memory.retrievedCount", "{{count}} memories", "count", len(mems)), func() {
			ui.Column(c).Margin(6.5, 0, 0, 0).Gap(4.875).Children(func() {
				for _, it := range mems {
					item(it.Content, 2)
				}
			})
		})
	}
	if len(tools) > 0 {
		section(i18n.T("chat.tools.selectedCount", "{{count}} tools", "count", len(tools)), func() {
			ui.Column(c).Margin(6.5, 0, 0, 0).Gap(3.25).Children(func() {
				for _, tool := range tools {
					item(i18n.T("chat.tools.items."+tool+".label", tool), 1)
				}
			})
		})
	}
	if len(skills) > 0 {
		section(i18n.T("chat.skills.selectedCount", "{{count}} skills", "count", len(skills)), func() {
			ui.Column(c).Margin(6.5, 0, 0, 0).Gap(3.25).Children(func() {
				for _, s := range skills {
					item(s, 1)
				}
			})
		})
	}
}
