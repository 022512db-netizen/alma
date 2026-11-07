package app

import "github.com/yetone/alma/desktop-native/internal/api"

// The Team page's entry points: the More menu's "Team" and the alma://team
// and alma://team/join deep links (TeamNavHost in App.tsx) run these.
func init() {
	palHooks["open-team"] = func(a *App) { a.cvTeamOpen("", "", "") }
	palTeamJoin = func(a *App, link string) { a.cvTeamOpen(link, "", "") }
}

// cvTeamA3OnEvent is useTeamHosting's listener: every team_status
// broadcast on /ws/threads refetches the hosting flag the sidebar's
// "Share with team" item rides on.
func (a *App) cvTeamA3OnEvent(ev api.Event) {
	if ev.Type == "team_status" {
		a.sbFetchTeam()
	}
}

// cvTeamScrollMem is TeamMessages' module-level scroll memory: per
// channel, the offset the reader left it at, or -1 for "at the bottom".
// It outlives leaving the page, as origin's Map does.
var cvTeamScrollMem = map[string]float32{}

// cvTeamScrollRecall is the offset to restore on entering channel id
// (-1: pin to the bottom, the default).
func cvTeamScrollRecall(id string) float32 {
	if v, ok := cvTeamScrollMem[id]; ok {
		return v
	}
	return -1
}

// cvTeamScrollRestore applies a remembered offset once the channel's rows
// have laid out (MaxY known), before the pin logic reads the position.
func cvTeamScrollRestore(st *cvTeamState) {
	if st.restoreY >= 0 && st.highlight != "" {
		st.restoreY = -1 // a jump to a message wins over the memory
	}
	if st.restoreY < 0 || st.loading || st.scroll.MaxY <= 0 {
		return
	}
	y := st.restoreY
	if y > st.scroll.MaxY {
		y = st.scroll.MaxY
	}
	st.scroll.Y = y
	st.pinned = st.scroll.MaxY-y < 48
	st.restoreY = -1
}

// cvTeamScrollRemember records where the reader is in the shown channel.
func cvTeamScrollRemember(st *cvTeamState) {
	if st.shown == "" || st.restoreY >= 0 || st.loading || st.scroll.MaxY <= 0 {
		return
	}
	if st.pinned {
		cvTeamScrollMem[st.shown] = -1
	} else {
		cvTeamScrollMem[st.shown] = st.scroll.Y
	}
}
