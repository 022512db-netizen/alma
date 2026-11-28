package app

// The agent's side of the browser (HomeAgentBrowsers +
// BackgroundAgentBrowsers + the iab:open-tab push): an agent request
// parks a tab in its workspace; workspaces not on screen keep that tab's
// page alive, invisibly, so a later visit to the thread takes it over.
//
// What drives it in Electron is IabManager in the main process (CDP on
// the guest web contents) behind /api/iab/*. Here the host bridge in
// br_iab.go (brIabNavigate) pushes agent tabs over /ws/iab-host; the
// stock alma-server needs server-patches/iab-native-host.patch for it.

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// bpIabOpenTab is the iab:open-tab handler: on screen, the tab opens in
// the dock behind the user's reading tab; off screen it is parked.
func (a *App) bpIabOpenTab(wsID, u, envID string) {
	if wsID == "" || u == "" {
		return
	}
	w := a.bpWorkspace(wsID)
	t := a.bpOpenForAgent(w, u, true, envID)
	a.bpEnsureView(w, t)
}

// bpParked lists the agent tabs of workspaces not on screen.
func (a *App) bpParked() []*bpTab {
	cur := ""
	if a.artOwner() != "" && a.artS().open { // a thread's dock, or a herdr chat's
		cur = bpWsKey(a.artS().wsID)
	}
	var out []*bpTab
	for key, w := range a.bpS().ws {
		if key == cur || w.agent == "" {
			continue
		}
		if !a.c4ParkAllowed(key, w) { // c4_agentcap.go: at most 4 background agent browsers
			continue
		}
		if t := w.find(w.agent); t != nil && !t.pinned && t.url != "" {
			if t.view == nil {
				a.bpEnsureView(w, t)
			}
			out = append(out, t)
		}
	}
	return out
}

// bpParkBox is where an agent's page parks off the panel, still
// painting (bpOverlays, k3LiveOverlays): at left 60, top 60, faded to
// nothing, and taking no input, what is in it included. PassThrough
// alone lets only the box itself pass the pointer: the viewport host
// around a page that emulates a phone's viewport (br_iab_viewport.go,
// macOS) took every press over the sidebar and the conversation under
// it, and no thread opened until the dock opened again (X: @AngkinLv).
func bpParkBox(c *ui.Context, key string, size func() (float32, float32)) ui.Element {
	return ui.Box(c.Key(key)).Absolute().Left(60).Top(60).Size(size()).PassThrough().IgnoreInput(true).Opacity(0)
}

// bpOverlays runs once per main-window frame: the PiP stack's server
// mirror and the parked agent pages (left 60, top 60, 1024×768, never
// taking a click).
func (a *App) bpOverlays(c *ui.Context, p *theme.Palette) {
	a.c4Frame(c) // c4_pip.go: tab restore, PiP reveal and anchoring
	a.bpPipServerSync()
	a.brIabPipFrame() // br_iab_pip.go
	for _, t := range a.bpParked() {
		if t.view == nil {
			continue
		}
		bpParkBox(c, "bp-park-"+t.id, a.z4ParkSize).Children(func() {
			a.brIabWebView(c, "bp-park-wv-"+t.id, t, true) // br_iab_viewport.go
		})
	}
	a.k3LiveOverlays(c) // k3_iablive.go: tabs a phone watches
}
