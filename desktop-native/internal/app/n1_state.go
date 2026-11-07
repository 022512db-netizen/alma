package app

// n1State is what the n1_* files (origin/main renderer catch-up) keep
// between frames.
type n1State struct {
	draftLoaded bool   // the new-chat draft was read back from the prefs
	draftSaved  string // the new-chat text last written to the prefs

	mr n1MRState // Settings → Remote Access (n1_mobilerelay.go)

	team n1TeamModelState // Settings → Team default model (n1_team.go)
}
