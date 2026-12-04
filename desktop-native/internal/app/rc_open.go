package app

// A remembered computer opened from Settings → Remote Access, or by a
// remote launch, shows in this window's native chat (rc_host.go), as the
// computer picker on the Alma side does. It opened the retired Electron
// renderer (connected.html, handoff_window.go) in a window of its own,
// the old UI (X: @Kling__Lab). That window stays the way for a link not
// remembered, and for when the native chat can't start (no local server
// yet, as in client-only mode).

import "time"

// rcOpenWait bounds how long an open waits for the herdr registry to read
// the remembered computers before it falls back to the legacy window.
const rcOpenWait = 5 * time.Second

// rcOpenHost shows the remembered computer id's chat in this window and
// brings the window forward. false: there is no native chat for it (yet).
// On the UI thread.
func (a *App) rcOpenHost(id string) bool {
	r := a.rcRoot()
	r.rcLoad()
	if r.rcKid(id) == nil {
		return false
	}
	r.rcSelect(id)
	r.menusShowWindow()
	return true
}

// rcOpenHostWait is rcOpenHost from another goroutine: it waits (up to
// rcOpenWait) for the remembered list while the local server is up. It
// blocks; not on the UI thread.
func (a *App) rcOpenHostWait(id string) bool {
	deadline := time.Now().Add(rcOpenWait)
	for {
		ch := make(chan [2]bool, 1)
		a.update(func() {
			r := a.rcRoot()
			ok := a.rcOpenHost(id)
			// Worth waiting only while the server is up and its herdr
			// registry has not read the remembered computers.
			wait := !ok && r.client != nil && (r.hds.reg == nil || !r.hds.reg.State().Ready)
			ch <- [2]bool{ok, wait}
		})
		res := <-ch
		if res[0] {
			return true
		}
		if !res[1] || time.Now().After(deadline) {
			return false
		}
		time.Sleep(250 * time.Millisecond)
	}
}
