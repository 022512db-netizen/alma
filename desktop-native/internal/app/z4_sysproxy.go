package app

import "time"

// z4SystemEvery is how often the forwarder looks at the system's proxy
// again for the connections it holds open (netproxy keeps an answer 5 s).
const z4SystemEvery = 5 * time.Second

// z4FollowSystem moves the browser's kept connections to the system's new
// proxy when it changes under the "system" setting: Chromium notices the
// OS's proxy change itself (its ProxyConfigService) and the page's next
// request takes the new route, its socket pools being keyed by proxy. New
// connections ask the system anyway; this closes the kept tunnels whose
// route the system moved, as reroute does after a settings change.
func (f *z4Forwarder) z4FollowSystem() {
	t := time.NewTicker(z4SystemEvery)
	defer t.Stop()
	for range t.C {
		if s := f.settings(); !s.Enabled || s.Type != "system" {
			continue
		}
		f.mu.Lock()
		n := len(f.tunnels)
		f.mu.Unlock()
		if n > 0 {
			f.reroute()
		}
	}
}
