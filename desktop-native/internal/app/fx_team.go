package app

// AgentModelSelector derives its list from useProviders(), which the
// providers socket keeps current: Team's Default model list follows a
// provider added, edited or removed while the page is open. The native
// list was fetched once per run; fxTeamModelsRefetch fetches it again on
// /ws/providers' change events (sync_ws.go), quietly — the selector keeps
// the list it shows until the new one arrives, as SWR does.
func (a *App) fxTeamModelsRefetch() {
	st := &a.n1.team
	if !st.asked || st.loading || a.client == nil {
		return
	}
	a.chFetchModels(func(opts []chModelOpt) { st.models = opts })
}
