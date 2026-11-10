package herdr

// A tab of another computer's Chrome, watched and driven from here: that
// computer's /ws/chrome?tab=<id> (the Remote Browser). The link a
// conversation there pointed at opens in a tab of its Chrome, with the
// sign-ins only that computer has, and the page streams here as JPEG
// frames in the tab's CSS pixels; taps, scrolls, typing and the address
// bar go back over the same socket. Each frame is acknowledged (ack=1), so
// that computer keeps only a few on their way: on a slow road the page shows
// late by a frame or two, not by everything still queued at the relay.
// What the tab plays comes too (audio=1), and plays here (browser_audio.go).

import (
	"encoding/base64"
	"strconv"
	"sync"
	"sync/atomic"
)

// BrowserTab is one tab of the strip.
type BrowserTab struct {
	ID, URL, Title string
	Loading        bool
}

// BrowserLiveState is the tab's state. Still is the last JPEG; Width and
// Height are the page's CSS size, the space taps are in.
type BrowserLiveState struct {
	Phase         ScreenPhase
	Width, Height float64
	Still         []byte
	StillSeq      uint64
	URL, Title    string
	Loading       bool
	Error         string
	Tabs          []BrowserTab
	ActiveID      string
	// Sound: the tab has played something since it was shown. Muted: not here.
	Sound, Muted bool
}

// BrowserLive is one remote Chrome tab while shown.
type BrowserLive struct {
	mu       sync.Mutex
	st       BrowserLiveState
	onChange func()
	// Set after the socket starts, whose first messages may already be in.
	sock atomic.Pointer[liveSocket]

	audio     *remoteAudio
	setVolume func(float64)
	stopAudio func()
	closed    bool
}

// NewBrowserLive connects to tab of b's Chrome.
func NewBrowserLive(b *Backend, tab int, onChange func()) *BrowserLive {
	l := &BrowserLive{st: BrowserLiveState{Phase: ScreenConnecting}, onChange: onChange}
	l.sock.Store(newLiveSocket(b, "/ws/chrome?ack=1&audio=1&tab="+strconv.Itoa(tab), l.receive, l.dropped))
	return l
}

// State is the current state.
func (l *BrowserLive) State() BrowserLiveState {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.st
}

func (l *BrowserLive) set(fn func(st *BrowserLiveState)) {
	l.mu.Lock()
	fn(&l.st)
	l.mu.Unlock()
	if l.onChange != nil {
		l.onChange()
	}
}

func (l *BrowserLive) dropped() bool {
	l.set(func(st *BrowserLiveState) {
		if st.Phase != ScreenError {
			st.Phase = ScreenConnecting
		}
	})
	return true
}

func (l *BrowserLive) page(msg map[string]any, st *BrowserLiveState) {
	if s, ok := msg["url"].(string); ok {
		st.URL = s
	}
	if s, ok := msg["title"].(string); ok {
		st.Title = s
	}
	st.Loading = msg["loading"] == true
}

func (l *BrowserLive) receive(msg map[string]any) {
	switch msg["type"] {
	case "status":
		l.set(func(st *BrowserLiveState) {
			st.Phase = ScreenUnbound
			if msg["bound"] == true {
				st.Phase = ScreenLivePhase
				st.Error = ""
			} else {
				st.Still = nil
			}
			if s, ok := msg["error"].(string); ok {
				st.Error = s
			}
			l.page(msg, st)
		})
	case "page":
		l.set(func(st *BrowserLiveState) { l.page(msg, st) })
	case "viewport":
		l.set(func(st *BrowserLiveState) {
			if w, h := num(msg["width"]), num(msg["height"]); w > 0 && h > 0 {
				st.Width, st.Height = w, h
			}
		})
	case "frame":
		s, _ := msg["data"].(string)
		if seq := num(msg["seq"]); seq > 0 {
			// Taken in: the next one can come (an older Alma there ignores it).
			l.send(map[string]any{"type": "frame_ack", "seq": seq})
		}
		img, err := base64.StdEncoding.DecodeString(s)
		if err != nil || len(img) == 0 {
			return
		}
		l.set(func(st *BrowserLiveState) {
			st.Still, st.StillSeq = img, st.StillSeq+1
			if w, h := num(msg["width"]), num(msg["height"]); w > 0 && h > 0 {
				st.Width, st.Height = w, h
			}
			if st.Phase != ScreenLivePhase {
				st.Phase = ScreenLivePhase
			}
		})
	case "audio":
		l.sound(msg)
	case "tabs":
		var tabs []BrowserTab
		list, _ := msg["tabs"].([]any)
		for _, v := range list {
			t, _ := v.(map[string]any)
			if t == nil {
				continue
			}
			id, _ := t["id"].(string)
			if id == "" {
				continue
			}
			bt := BrowserTab{ID: id, Loading: t["loading"] == true}
			bt.URL, _ = t["url"].(string)
			bt.Title, _ = t["title"].(string)
			tabs = append(tabs, bt)
		}
		active, _ := msg["activeId"].(string)
		l.set(func(st *BrowserLiveState) {
			if st.ActiveID != "" && active != st.ActiveID {
				// Another tab: its page, not the last one's, until frames come.
				st.Still = nil
				st.Sound = false
				if l.audio != nil {
					l.audio.reset()
				}
				for _, t := range tabs {
					if t.ID == active {
						st.URL, st.Title, st.Loading = t.URL, t.Title, t.Loading
					}
				}
			}
			st.Tabs, st.ActiveID = tabs, active
		})
	case "error":
		if s, ok := msg["message"].(string); ok {
			l.set(func(st *BrowserLiveState) { st.Error = s })
		}
	}
}

func (l *BrowserLive) send(msg map[string]any) {
	if sock := l.sock.Load(); sock != nil {
		sock.send(msg)
	}
}

// Tap clicks at x, y in the page's CSS pixels; Double double-clicks.
func (l *BrowserLive) Tap(x, y float64) { l.send(map[string]any{"type": "tap", "x": x, "y": y}) }
func (l *BrowserLive) Double(x, y float64) {
	l.send(map[string]any{"type": "double_tap", "x": x, "y": y})
}

// Scroll scrolls at x, y by dx, dy CSS pixels.
func (l *BrowserLive) Scroll(x, y, dx, dy float64) {
	l.send(map[string]any{"type": "scroll", "x": x, "y": y, "dx": dx, "dy": dy})
}

// Text types text into the focused field.
func (l *BrowserLive) Text(text string) { l.send(map[string]any{"type": "text", "text": text}) }

// Key presses a key by its DOM name, with modifiers as "cmd+shift+z".
func (l *BrowserLive) Key(key string) { l.send(map[string]any{"type": "key", "key": key}) }

// Navigate opens what was typed in the address bar.
func (l *BrowserLive) Navigate(address string) {
	l.set(func(st *BrowserLiveState) { st.URL, st.Loading = address, true })
	l.send(map[string]any{"type": "navigate", "url": address})
}

func (l *BrowserLive) Back()    { l.send(map[string]any{"type": "back"}) }
func (l *BrowserLive) Forward() { l.send(map[string]any{"type": "forward"}) }
func (l *BrowserLive) Reload()  { l.send(map[string]any{"type": "reload"}) }

// ViewTab, CloseTab and NewTab work the strip.
func (l *BrowserLive) ViewTab(id string) {
	l.send(map[string]any{"type": "tab", "action": "view", "id": id})
}
func (l *BrowserLive) CloseTab(id string) {
	l.send(map[string]any{"type": "tab", "action": "close", "id": id})
}
func (l *BrowserLive) NewTab() { l.send(map[string]any{"type": "tab", "action": "new"}) }

// Close disconnects.
func (l *BrowserLive) Close() {
	l.closeSound()
	l.sock.Load().close()
}

// OpenURLResult is where POST /api/herdr/open-url opened a link: a tab of
// that computer's Chrome (ChromeTab > 0, the Remote Browser) or a window of
// its default browser (Window, nil when it can't tell).
type OpenURLResult struct {
	ChromeTab int
	Window    *ScreenWindow
}
