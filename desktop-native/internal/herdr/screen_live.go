package herdr

// A remembered computer's whole screen, watched and driven from here: that
// computer's /ws/screen. A port of origin src/lib/herdr/screenLive.ts, but
// for its WebRTC video: the native client shows the JPEG stills the socket
// sends and never asks for rtc_start, so input goes over the socket too.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// liveSocket is a socket that reconnects after min(8, 1.6^n) s until
// closed, and redials at once when kicked (the tunnel came back).
type liveSocket struct {
	b       *Backend
	path    string
	receive func(msg map[string]any)
	// dropped is told the socket closed; it returns false to stay down.
	dropped func() bool

	mu         sync.Mutex
	ws         *websocket.Conn
	reconnects int
	retry      *time.Timer
	kickedAt   time.Time
	closed     bool
	ctx        context.Context
	cancel     context.CancelFunc
	// out queues what is sent, in order, off the caller's thread.
	out chan []byte
	// closing is the socket close() took; the writer closes it after
	// what was queued before (a nil in out).
	closing *websocket.Conn
}

// redialWindow: a socket that closes this soon after the tunnel moved was
// closed by the move.
const redialWindow = 3 * time.Second

func newLiveSocket(b *Backend, path string, receive func(map[string]any), dropped func() bool) *liveSocket {
	s := newIdleSocket(b, path, receive, dropped)
	s.start()
	return s
}

// newIdleSocket is a socket that connects once started.
func newIdleSocket(b *Backend, path string, receive func(map[string]any), dropped func() bool) *liveSocket {
	ctx, cancel := context.WithCancel(context.Background())
	return &liveSocket{b: b, path: path, receive: receive, dropped: dropped, ctx: ctx, cancel: cancel, out: make(chan []byte, 256)}
}

func (s *liveSocket) start() {
	go s.connect()
	go s.writer()
}

func (s *liveSocket) connect() {
	ws, err := s.b.Dial(s.ctx, s.path)
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		if ws != nil {
			ws.CloseNow()
		}
		return
	}
	if err != nil {
		s.mu.Unlock()
		s.onClose()
		return
	}
	s.ws = ws
	s.reconnects = 0
	s.mu.Unlock()
	for {
		typ, data, err := ws.Read(s.ctx)
		if err != nil {
			break
		}
		if typ != websocket.MessageText {
			continue
		}
		var msg map[string]any
		if json.Unmarshal(data, &msg) != nil {
			continue
		}
		s.receive(msg)
	}
	s.mu.Lock()
	if s.ws == ws {
		s.ws = nil
	}
	s.mu.Unlock()
	ws.CloseNow()
	s.onClose()
}

func (s *liveSocket) onClose() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()
	if s.dropped != nil && !s.dropped() {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	var delay time.Duration
	if time.Since(s.kickedAt) >= redialWindow {
		delay = time.Duration(math.Min(8, math.Pow(1.6, float64(s.reconnects))) * float64(time.Second))
		s.reconnects++
	}
	s.retry = time.AfterFunc(delay, func() {
		s.mu.Lock()
		s.retry = nil
		closed := s.closed
		s.mu.Unlock()
		if !closed {
			s.connect()
		}
	})
}

// kick redials now: a socket waiting out its backoff dials at once, and
// one the switch is closing redials without waiting.
func (s *liveSocket) kick() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.kickedAt = time.Now()
	if s.ws != nil || s.retry == nil {
		s.mu.Unlock()
		return
	}
	s.retry.Stop()
	s.retry = nil
	s.reconnects = 0
	s.mu.Unlock()
	go s.connect()
}

// send sends msg when the socket is open, else drops it.
func (s *liveSocket) send(msg any) {
	s.mu.Lock()
	open := s.ws != nil
	s.mu.Unlock()
	if !open {
		return
	}
	buf, err := json.Marshal(msg)
	if err != nil {
		return
	}
	select {
	case s.out <- buf:
	default: // a stalled link drops input rather than the UI
	}
}

func (s *liveSocket) writer() {
	for {
		select {
		case <-s.ctx.Done():
			return
		case buf := <-s.out:
			s.mu.Lock()
			ws := s.ws
			if ws == nil {
				ws = s.closing
			}
			s.mu.Unlock()
			if buf == nil {
				// close(): what was queued before went; now close.
				s.cancel()
				if ws != nil {
					ws.Close(websocket.StatusNormalClosure, "")
				}
				return
			}
			if ws == nil {
				continue
			}
			ctx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
			_ = ws.Write(ctx, websocket.MessageText, buf)
			cancel()
		}
	}
}

func (s *liveSocket) close() {
	s.mu.Lock()
	s.closed = true
	if s.retry != nil {
		s.retry.Stop()
		s.retry = nil
	}
	ws := s.ws
	s.ws = nil
	s.closing = ws
	s.mu.Unlock()
	if ws != nil {
		// What was queued last (rtc_stop) still goes first, as a
		// browser's send before close does.
		select {
		case s.out <- nil:
			return
		default:
		}
	}
	s.cancel()
	if ws != nil {
		ws.Close(websocket.StatusNormalClosure, "")
	}
}

// ScreenPhase is where a remote screen is.
type ScreenPhase string

const (
	ScreenConnecting ScreenPhase = "connecting"
	ScreenLivePhase  ScreenPhase = "live"
	ScreenUnbound    ScreenPhase = "unbound"
	ScreenError      ScreenPhase = "error"
)

// ScreenLiveState is a remote screen's state. Still is the last JPEG.
type ScreenLiveState struct {
	Phase         ScreenPhase
	Width, Height float64
	Still         []byte
	// StillSeq counts stills, for image caches.
	StillSeq uint64
	Error    string
	// Video: WebRTC video shows (VideoFrame), not stills.
	Video bool
	// Window is the one window shown instead of the whole screen, nil for
	// the screen. WindowClosed: the window asked for is gone, and the
	// whole screen shows again.
	Window       *ScreenWindow
	WindowClosed bool
	// LocalPointer: the picture leaves that computer's cursor out, so this
	// computer's own pointer over it is the one. Until it says (an older
	// one, or a capture that can't leave it out) its cursor in the picture
	// is the pointer, and this computer's is hidden over it: two pointers,
	// one trailing the other by the video's delay, is what it would be
	// otherwise.
	LocalPointer bool
	// Displays are that computer's screens to pick from (the main one
	// first), empty where it can't choose; DisplayID is the one shown.
	Displays  []ScreenDisplay
	DisplayID int
	// Workspaces are the shown monitor's workspaces (Hyprland, Sway), in
	// the bar's order; empty where the desktop has none to switch.
	Workspaces []ScreenWorkspace
}

// ScreenWorkspace is one of the shown monitor's workspaces: ID is what
// Workspace switches to it with, Apps its windows' apps.
type ScreenWorkspace struct {
	ID, Name string
	Active   bool
	Apps     []string
}

func parseWorkspaces(v any) []ScreenWorkspace {
	arr, _ := v.([]any)
	var out []ScreenWorkspace
	for _, x := range arr {
		m, ok := x.(map[string]any)
		if !ok {
			continue
		}
		w := ScreenWorkspace{Active: m["active"] == true}
		w.ID, _ = m["id"].(string)
		w.Name, _ = m["name"].(string)
		if w.ID == "" {
			continue
		}
		if w.Name == "" {
			w.Name = w.ID
		}
		apps, _ := m["apps"].([]any)
		for _, a := range apps {
			if s, ok := a.(string); ok && s != "" {
				w.Apps = append(w.Apps, s)
			}
		}
		out = append(out, w)
	}
	return out
}

// ScreenDisplay is one of the remote computer's screens.
type ScreenDisplay struct {
	ID            int
	Name          string
	Width, Height float64
	Primary       bool
}

// ScreenQuality is a viewer's video preset: the short edge's ceiling in
// pixels (0: the screen's own), frames a second and kilobits a second.
type ScreenQuality struct {
	MaxShort, FPS, Kbps int
}

func (q ScreenQuality) msg() map[string]any {
	return map[string]any{"maxShort": q.MaxShort, "fps": q.FPS, "kbps": q.Kbps}
}

// ScreenWindow is a window shown alone: a browser a link was opened in.
type ScreenWindow struct {
	ID    int
	App   string
	Title string
}

// ScreenLive is one remote screen while shown.
type ScreenLive struct {
	mu       sync.Mutex
	st       ScreenLiveState
	onChange func()
	// OnClipboard is told what was copied there, so it can be pasted here.
	onClipboard func(string)
	sock        *liveSocket
	rtc         *rtcLink
	// moused: this connection was told the pointer is drawn here.
	moused bool
}

// NewScreenLive connects to b's /ws/screen.
func NewScreenLive(b *Backend, onChange func(), onClipboard func(string)) *ScreenLive {
	return NewScreenLiveWindow(b, 0, onChange, onClipboard)
}

// NewScreenLiveWindow shows one window of b's screen (a CGWindowID; 0 for
// the whole screen). A computer that can't show one window alone shows the
// screen.
func NewScreenLiveWindow(b *Backend, window int, onChange func(), onClipboard func(string)) *ScreenLive {
	return NewScreenLiveOn(b, window, 0, nil, onChange, onClipboard)
}

// NewScreenLiveOn shows one window (0: the whole screen) of display (0:
// the main one), its video held to quality (nil: the host's default).
func NewScreenLiveOn(b *Backend, window, display int, quality *ScreenQuality, onChange func(), onClipboard func(string)) *ScreenLive {
	l := &ScreenLive{st: ScreenLiveState{Phase: ScreenConnecting}, onChange: onChange, onClipboard: onClipboard}
	var q []string
	if window > 0 {
		q = append(q, "window="+strconv.Itoa(window))
	}
	if display > 0 {
		q = append(q, "display="+strconv.Itoa(display))
	}
	path := "/ws/screen"
	if len(q) > 0 {
		path += "?" + strings.Join(q, "&")
	}
	l.sock = newIdleSocket(b, path, l.receive, l.dropped)
	l.rtc = newRTCLink(l.sock, false, func() bool { return l.State().Phase == ScreenLivePhase }, l.videoChanged, l.frameShown)
	l.rtc.hevc = true
	if quality != nil {
		l.rtc.quality = quality.msg()
	}
	l.sock.start()
	return l
}

// SetQuality holds the video to q from now on.
func (l *ScreenLive) SetQuality(q ScreenQuality) { l.rtc.setQuality(q.msg()) }

// SetBackground tells the host nobody looks at the screen (true) or
// someone does again: unseen, the video drops to a few frames a second.
func (l *ScreenLive) SetBackground(b bool) { l.rtc.setBackground(b) }

func parseDisplays(v any) []ScreenDisplay {
	arr, _ := v.([]any)
	var out []ScreenDisplay
	for _, x := range arr {
		m, ok := x.(map[string]any)
		if !ok {
			continue
		}
		d := ScreenDisplay{ID: int(num(m["id"])), Width: num(m["width"]), Height: num(m["height"]), Primary: m["primary"] == true}
		d.Name, _ = m["name"].(string)
		out = append(out, d)
	}
	return out
}

// State is the current state.
func (l *ScreenLive) State() ScreenLiveState {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.st
}

func (l *ScreenLive) set(fn func(st *ScreenLiveState)) {
	l.mu.Lock()
	fn(&l.st)
	l.mu.Unlock()
	if l.onChange != nil {
		l.onChange()
	}
}

func (l *ScreenLive) dropped() bool {
	l.rtc.dropped()
	l.mu.Lock()
	l.moused = false
	l.mu.Unlock()
	l.set(func(st *ScreenLiveState) {
		st.LocalPointer = false
		if st.Phase != ScreenError {
			st.Phase = ScreenConnecting
		}
	})
	return true
}

func num(v any) float64 {
	f, _ := v.(float64)
	return f
}

func (l *ScreenLive) receive(msg map[string]any) {
	switch msg["type"] {
	case "status":
		bound := msg["bound"] == true
		l.set(func(st *ScreenLiveState) {
			st.Phase = ScreenUnbound
			if bound {
				st.Phase = ScreenLivePhase
			}
			if w := num(msg["width"]); w != 0 {
				st.Width = w
			}
			if h := num(msg["height"]); h != 0 {
				st.Height = h
			}
			st.Error, _ = msg["error"].(string)
			st.Window = nil
			if w, ok := msg["window"].(map[string]any); ok {
				win := &ScreenWindow{ID: int(num(w["id"]))}
				win.App, _ = w["app"].(string)
				win.Title, _ = w["title"].(string)
				st.Window = win
			}
			if msg["windowClosed"] == true {
				st.WindowClosed = true
			}
			if _, ok := msg["displays"]; ok {
				st.Displays = parseDisplays(msg["displays"])
			}
			if id := num(msg["displayId"]); id != 0 {
				st.DisplayID = int(id)
			}
		})
		if bound {
			// The mouse here is the pointer (the phone's mouse mode): that
			// computer leaves its own cursor out of the picture where it
			// can, and says so (pointer).
			l.mu.Lock()
			tell := !l.moused
			l.moused = true
			l.mu.Unlock()
			if tell && l.sock != nil {
				l.sock.send(map[string]any{"type": "mouse_mode", "on": true})
			}
			l.rtc.started()
		}
	case "workspaces":
		ws := parseWorkspaces(msg["workspaces"])
		l.set(func(st *ScreenLiveState) { st.Workspaces = ws })
	case "pointer":
		local := msg["phone"] == true
		l.set(func(st *ScreenLiveState) { st.LocalPointer = local })
	case "cursor", "scroll_info", "focus":
		// The mouse mode's cursor shape and scrollbar: the phone's.
	case "frame":
		if s, ok := msg["data"].(string); ok && !l.rtc.Video() {
			if img, err := base64.StdEncoding.DecodeString(s); err == nil {
				l.set(func(st *ScreenLiveState) { st.Still, st.StillSeq = img, st.StillSeq+1 })
			}
		}
	case "error":
		if s, ok := msg["message"].(string); ok {
			l.set(func(st *ScreenLiveState) { st.Error = s })
		}
	case "clipboard":
		if s, ok := msg["text"].(string); ok && l.onClipboard != nil {
			l.onClipboard(s)
		}
	default:
		l.rtc.receive(msg)
	}
}

// videoChanged: video started or stopped, or a frame came.
func (l *ScreenLive) videoChanged() {
	v := l.rtc.Video()
	l.set(func(st *ScreenLiveState) {
		st.Video = v
		if v {
			st.Still = nil
		}
	})
}

// VideoFrame is the newest video frame and its number, nil without video.
// The frame stays as it is until the next call.
func (l *ScreenLive) VideoFrame() (*image.RGBA, uint64) { return l.rtc.Frame() }

// ScreenPointer is a pointer action: move, down, up, click, double, right,
// middle; x and y are fractions of the screen.
func (l *ScreenLive) Pointer(action string, x, y float64) {
	l.rtc.input(map[string]any{"type": "pointer", "action": action, "x": x, "y": y})
}

// Scroll scrolls at x, y by dx, dy pixels.
func (l *ScreenLive) Scroll(x, y, dx, dy float64) {
	l.rtc.input(map[string]any{"type": "scroll", "x": x, "y": y, "dx": dx, "dy": dy})
}

// Text types text there.
func (l *ScreenLive) Text(text string) { l.rtc.input(map[string]any{"type": "text", "text": text}) }

// Key presses a key by name, as "cmd+shift+left".
func (l *ScreenLive) Key(key string) { l.rtc.input(map[string]any{"type": "key", "key": key}) }

// Workspace shows one of the monitor's workspaces (an ID from Workspaces).
func (l *ScreenLive) Workspace(id string) {
	if l.sock != nil {
		l.sock.send(map[string]any{"type": "workspace", "id": id})
	}
}

// Clipboard sets the clipboard there; paste pastes it too.
func (l *ScreenLive) Clipboard(text string, paste bool) {
	l.rtc.input(map[string]any{"type": "clipboard", "text": text, "paste": paste})
}

// Close disconnects.
func (l *ScreenLive) Close() {
	l.rtc.close()
	l.sock.close()
}

// frameShown: a new video frame waits to be shown.
func (l *ScreenLive) frameShown() {
	if l.onChange != nil {
		l.onChange()
	}
}
