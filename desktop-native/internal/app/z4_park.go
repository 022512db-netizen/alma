package app

import "sync"

// The size a page is mounted at while it is kept painting off screen (an
// agent's page parked for another workspace, a tab only the phone
// watches): the browser panel's last page size, as ArtifactSidebar's
// keep-alive host and BackgroundAgentBrowsers take browserRect, and
// 1024x768 before the panel was ever shown.

var (
	z4ParkMu    sync.Mutex
	z4ParkSizes = map[*App][2]float32{}
)

// z4ParkSize is that size (UI thread).
func (a *App) z4ParkSize() (float32, float32) {
	z := a.bzS()
	r, tab := z.page, z.pageTab
	z4ParkMu.Lock()
	defer z4ParkMu.Unlock()
	// A viewport override draws the page smaller than the panel: keep the
	// size from before it.
	if vp := brIabVpOf(tab); r.W >= 1 && r.H >= 1 && (vp == nil || vp.cdp) {
		z4ParkSizes[a] = [2]float32{r.W, r.H}
	}
	if s, ok := z4ParkSizes[a]; ok {
		return s[0], s[1]
	}
	return 1024, 768
}
