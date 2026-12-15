package app

// A remembered computer opened from Settings → Remote Access, or by a
// remote launch, shows in this window's native chat (rc_host.go), as the
// computer picker on the Alma side does. It used to open the retired
// Electron renderer (connected.html) in a window of its own (X:
// @Kling__Lab); every computer is native now, client-only included, where
// the registry runs without a local server (hdsConnectClientOnly).

import "time"

// rcOpenWait bounds how long an open waits for the herdr registry to read
// the remembered computers.
const rcOpenWait = 5 * time.Second

// rcOpenHost shows the remembered computer id's chat in this window and
// brings the window forward. false: there is no native chat for it (yet).
// On the UI thread.
func (a *App) rcOpenHost(id string) bool {
	return a.rcOpenHostMode(id, false, false)
}

func (a *App) rcOpenHostMode(id string, stay, restoring bool) bool {
	r := a.rcRoot()
	r.rcLoad()
	if r.rcKid(id) == nil {
		return false
	}
	if restoring {
		r.updRestoreWithApply(func() { r.rcPick(id, stay) })
	} else {
		r.rcPick(id, stay)
	}
	if restoring && r.updRestoreIsSilentLaunch() {
		r.menusShowWindowSilent()
	} else {
		r.menusShowWindow()
	}
	return true
}

// rcOpenHostWait is rcOpenHost from another goroutine: it waits (up to
// rcOpenWait) for the herdr registry to start and read the remembered
// computers. It blocks; not on the UI thread.
func (a *App) rcOpenHostWait(id string) bool {
	return a.rcOpenHostWaitMode(id, false, false)
}

// rcOpenHostRestoreWait is rcOpenHostWait invoked by gd1OpenRemoteHost
// while a post-update restore is active: it keeps Herdr open when restoring
// an /agents route and marks the host switch as restore-originated so it
// never self-cancels the pending restore.
func (a *App) rcOpenHostRestoreWait(id string, stay bool) bool {
	return a.rcOpenHostWaitMode(id, stay, true)
}

func (a *App) rcOpenHostWaitMode(id string, stay, restoring bool) bool {
	deadline := time.Now().Add(rcOpenWait)
	for {
		ch := make(chan [2]bool, 1)
		a.update(func() {
			r := a.rcRoot()
			ok := a.rcOpenHostMode(id, stay, restoring)
			// Worth waiting only while the herdr registry has not read
			// the remembered computers (or, starting, is not made yet).
			wait := !ok && (r.hds.reg == nil || !r.hds.reg.State().Ready)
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
