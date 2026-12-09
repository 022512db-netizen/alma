package server

// G147: herdr open-url's hooks with herdr on Go (index.ts herdrB88ForGo's
// windows and chromeOpen). Node's herdr service, which the bridge's
// windows and chrome-open ops asked, is not running there, so open-url
// found no window to bring forward and never opened a page in Chrome.

import (
	"context"
	"time"
)

// The longest open-url waits on each: the helper may be started first,
// and a tab is opened through the Chrome Relay's extension.
var (
	herdrWindowsTimeout = 20 * time.Second
	herdrChromeTimeout  = 45 * time.Second
)

// herdrScreenWindows is windows(): the screen helper's window list over
// Go's own connection (nil: null, as off macOS or without the helper).
func (s *Server) herdrScreenWindows() (any, error) {
	d := s.cuDriver
	if d == nil {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), herdrWindowsTimeout)
	defer cancel()
	return d.ScreenWindows(ctx)
}

// herdrChromeOpen is chromeOpen(url), in Node, where /ws/chrome keeps the
// tabs it opened for a viewer (ok false: the relay is not connected). With
// the relay's socket on Go, a relay that is not connected is answered here.
func (s *Server) herdrChromeOpen(url string) (any, bool, error) {
	if s.ChromeLive != nil { // G198: the tab is kept for Go's /ws/chrome
		if !s.Chrome.Connected() {
			return nil, false, nil
		}
		tab, err := s.ChromeLive.Open(url)
		if err != nil {
			return nil, false, err
		}
		return float64(tab), true, nil
	}
	if s.Bridge == nil || s.Chrome != nil && !s.Chrome.Connected() {
		return nil, false, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), herdrChromeTimeout)
	defer cancel()
	return s.Bridge.HerdrChromeOpen(ctx, url)
}
