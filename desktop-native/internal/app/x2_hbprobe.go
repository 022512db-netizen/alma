package app

// x2HbServerProbe is the server's fallback when a Quick Chat send carries
// no hummingbirdContext (excluded, or nothing captured): server.ts runs
// probeFocusedWindow({timeoutMs: 300}) at send time and pings
// quick-chat-needs-ax-permission only when that probe's source is 'empty'
// (no pid to traverse and no browser URL) and macOS denies Alma
// Accessibility. Its own AX trust alone is not the decision: with a pid
// the traversal comes back (source 'partial'), and no modal opens. The
// probe spawns, so it runs off the UI thread, as the server's does.
func (a *App) x2HbServerProbe() {
	if !hbSupported {
		return // probeFocusedWindow is null off macOS
	}
	go func() {
		f := hbFrontFn(200)
		if f == nil {
			return
		}
		var t *hbTraversal
		if f.Pid != nil && *f.Pid > 0 {
			t = hbTraverseFn(*f.Pid, hbDeref(f.BundleID), hbDeref(f.URL))
		}
		if t == nil && f.URL == nil && f.PermissionDenied {
			a.hbShowAxModal()
			a.hbRefresh()
		}
	}()
}
