package app

import (
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// ProjectSidebar's DiffStatsBadge: a project thread row's "Last activity"
// line ends in the +N / -N its Edit and Write calls made. Each mounted row
// fetches its own (SWR ['thread-diff-stats', id]: 60s dedupe, refreshed
// every 2 minutes while mounted, no retry on error).

type fa1Diff struct {
	add, del  int
	ok        bool
	fetchedAt time.Time
	seen      time.Time
	inflight  bool
}

type fa1DiffState struct {
	by map[string]*fa1Diff
}

var fa1DiffStates = map[*App]*fa1DiffState{}

const (
	fa1DiffDedupe  = 60 * time.Second
	fa1DiffRefresh = 120 * time.Second
)

func (a *App) fa1Diffs() *fa1DiffState {
	st := fa1DiffStates[a]
	if st == nil {
		st = &fa1DiffState{by: map[string]*fa1Diff{}}
		fa1DiffStates[a] = st
	}
	return st
}

// fa1DiffOf returns the thread's stats, fetching them when the row mounts
// (outside the dedupe window) and every refresh interval while mounted.
func (a *App) fa1DiffOf(id string) *fa1Diff {
	st := a.fa1Diffs()
	d := st.by[id]
	if d == nil {
		d = &fa1Diff{}
		st.by[id] = d
	}
	now := time.Now()
	mounting := d.seen.IsZero() || now.Sub(d.seen) > time.Second
	d.seen = now
	c := a.client
	if c == nil || d.inflight {
		return d
	}
	since := now.Sub(d.fetchedAt)
	if !d.fetchedAt.IsZero() && since < fa1DiffRefresh && !(mounting && since >= fa1DiffDedupe) {
		return d
	}
	d.inflight = true
	go func() {
		add, del, _, err := c.ThreadDiffStats(a.ctx, id)
		a.update(func() {
			d.inflight = false
			d.fetchedAt = time.Now()
			if err == nil {
				d.add, d.del, d.ok = add, del, true
			}
			// the 2-minute refresh: a frame then, so a mounted row asks again
			time.AfterFunc(fa1DiffRefresh+time.Second, func() { a.update(func() {}) })
		})
	}()
	return d
}

// fa1ProjSubLine is the row's second line: `text-[10px]
// text-muted-foreground/55 mt-px flex items-center gap-1`, the truncated
// time, then the badge (ml-auto).
func (a *App) fa1ProjSubLine(c *ui.Context, p *theme.Palette, id string, _ string, line func() ui.Element) {
	d := a.fa1DiffOf(id)
	if !d.ok || d.add == 0 && d.del == 0 {
		line().Margin(1, 0, 0, 0)
		return
	}
	ui.Row(c).AlignItems(ui.Center).Gap(3.25).Margin(1, 0, 0, 0).Children(func() {
		line().Shrink(1).MinWidth(0)
		ui.Spacer(c)
		fa1DiffBadge(c, p, d.add, d.del)
	})
}

// fa1DiffBadge: inline-flex items-center gap-0.5 text-[9.5px] tabular-nums
// tracking-wide; + emerald-600/60 (dark emerald-400/50) font-medium, a
// muted/30 slash, - rose-600/50 (dark rose-400/40).
func fa1DiffBadge(c *ui.Context, p *theme.Palette, add, del int) {
	addC, delC := artGEmerald600.Alpha(0.6), artGRose600.Alpha(0.5)
	if p.Dark {
		addC, delC = artGEmerald400.Alpha(0.5), artGRose400.Alpha(0.4)
	}
	txt := func(s string, col ui.Color, w int) {
		ui.Text(c, s).FontSize(9.5).LineHeight(1.429).FontWeight(w).LetterSpacing(0.2375).FontFeatures("tnum").TextColor(col).NoWrap()
	}
	ui.Row(c).AlignItems(ui.Center).Gap(1.625).Shrink(0).Children(func() {
		if add > 0 {
			txt("+"+strconv.Itoa(add), addC, 500)
		}
		if add > 0 && del > 0 {
			txt("/", p.MutedForeground.Alpha(0.3), 400)
		}
		if del > 0 {
			txt("-"+strconv.Itoa(del), delC, 500)
		}
	})
}
