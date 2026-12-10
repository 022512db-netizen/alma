package linuxscreen

// wayland-pointer.ts and screen-click.ts: a second mouse for a wlroots
// Wayland desktop (Sway, Hyprland, river…), just enough of the Wayland wire
// protocol to bind zwlr_virtual_pointer_manager_v1 and post motion,
// buttons and wheel through it. None of these requests carry file
// descriptors, so a plain unix socket is all it takes; no helper binary,
// no /dev/uinput. And one pointer action played out as a hand would.

import (
	"encoding/binary"
	"errors"
	"io"
	"math"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const pointerManager = "zwlr_virtual_pointer_manager_v1"

// Linux input button codes.
const (
	BtnLeft   = 0x110
	BtnRight  = 0x111
	BtnMiddle = 0x112
)

// Requests by opcode.
const (
	displaySync           = 0
	displayGetRegistry    = 1
	registryBind          = 0
	managerCreate         = 0
	pointerMotionAbsolute = 1
	pointerButton         = 2
	pointerAxis           = 3
	pointerFrame          = 4
	pointerAxisSource     = 5
)

// The ids this client gives its objects.
const (
	wlDisplay  = 1
	wlRegistry = 2
	wlCallback = 3
	managerID  = 4
	pointerID  = 5
)

// warg is one request argument: a uint, an int, a fixed-point number or a
// string.
type warg struct {
	kind byte // 'u', 'i', 'f', 's'
	u    uint32
	i    int32
	f    float64
	s    string
}

func wu(v uint32) warg  { return warg{kind: 'u', u: v} }
func wf(v float64) warg { return warg{kind: 'f', f: v} }
func ws(v string) warg  { return warg{kind: 's', s: v} }

// wireMessage is one Wayland message: object, size and opcode, then the
// arguments, strings NUL-ended and padded to 4 bytes.
func wireMessage(object, opcode uint32, args ...warg) []byte {
	var body []byte
	for _, a := range args {
		switch a.kind {
		case 's':
			str := append([]byte(a.s), 0)
			body = binary.LittleEndian.AppendUint32(body, uint32(len(str)))
			body = append(body, str...)
			body = append(body, make([]byte, (4-len(str)%4)%4)...)
		case 'i':
			body = binary.LittleEndian.AppendUint32(body, uint32(a.i))
		case 'f':
			body = binary.LittleEndian.AppendUint32(body, uint32(int32(jsRound(a.f*256))))
		default:
			body = binary.LittleEndian.AppendUint32(body, a.u)
		}
	}
	head := binary.LittleEndian.AppendUint32(nil, object)
	head = binary.LittleEndian.AppendUint32(head, uint32(8+len(body))<<16|opcode)
	return append(head, body...)
}

// SocketPath is the compositor's socket: WAYLAND_DISPLAY, under
// XDG_RUNTIME_DIR unless absolute; "" with no Wayland display.
func SocketPath(getenv func(string) string) string {
	name := getenv("WAYLAND_DISPLAY")
	if name == "" {
		return ""
	}
	if filepath.IsAbs(name) || (len(name) > 0 && name[0] == '/') {
		return name
	}
	dir := getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		return ""
	}
	return dir + "/" + name
}

// Wayland reaches the compositor. Dial is the unix socket (net.Dial
// "unix" when nil); Timeout how long it may take to answer (3s when 0);
// Now the requests' millisecond clock (time.Now when nil).
type Wayland struct {
	Dial    func(path string) (net.Conn, error)
	Timeout time.Duration
	Now     func() time.Time
}

func (w *Wayland) dial(path string) (net.Conn, error) {
	if path == "" {
		return nil, errors.New("WAYLAND_DISPLAY is not set")
	}
	if w.Dial != nil {
		return w.Dial(path)
	}
	return net.Dial("unix", path)
}

func (w *Wayland) timeout() time.Duration {
	if w.Timeout > 0 {
		return w.Timeout
	}
	return 3 * time.Second
}

// event is one message from the compositor.
type event struct {
	object, opcode uint32
	body           []byte
}

// readEvent reads one message; the errors are the ones Node gives.
func readEvent(c net.Conn) (event, error) {
	var head [8]byte
	if _, err := io.ReadFull(c, head[:]); err != nil {
		return event{}, wireErr(err)
	}
	object := binary.LittleEndian.Uint32(head[:4])
	word := binary.LittleEndian.Uint32(head[4:])
	size := int(word >> 16)
	if size < 8 {
		return event{}, errors.New("The Wayland connection closed")
	}
	body := make([]byte, size-8)
	if _, err := io.ReadFull(c, body); err != nil {
		return event{}, wireErr(err)
	}
	return event{object, word & 0xffff, body}, nil
}

func wireErr(err error) error {
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() || errors.Is(err, os.ErrDeadlineExceeded) {
		return errors.New("The Wayland compositor did not answer")
	}
	return errors.New("The Wayland connection closed")
}

// wstring is a string argument at body[at:]: its length word, then the
// bytes without the NUL; next is where the argument after it starts.
func wstring(body []byte, at int) (s string, next int, ok bool) {
	if at+4 > len(body) {
		return "", 0, false
	}
	n := int(binary.LittleEndian.Uint32(body[at:]))
	if n < 1 || at+4+n > len(body) {
		return "", 0, false
	}
	return string(body[at+4 : at+4+n-1]), at + 4 + n + (4-n%4)%4, true
}

func (w *Wayland) hello(c net.Conn) error {
	_ = c.SetDeadline(time.Now().Add(w.timeout()))
	if _, err := c.Write(wireMessage(wlDisplay, displayGetRegistry, wu(wlRegistry))); err != nil {
		return wireErr(err)
	}
	if _, err := c.Write(wireMessage(wlDisplay, displaySync, wu(wlCallback))); err != nil {
		return wireErr(err)
	}
	return nil
}

// Globals are the interfaces the compositor offers (wl_registry globals),
// e.g. zwlr_screencopy_manager_v1 where grim can grab the screen without
// asking.
func (w *Wayland) Globals(path string) (map[string]bool, error) {
	c, err := w.dial(path)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	if err := w.hello(c); err != nil {
		return nil, err
	}
	found := map[string]bool{}
	for {
		e, err := readEvent(c)
		if err != nil {
			return nil, err
		}
		switch {
		case e.object == wlRegistry && e.opcode == 0:
			if iface, _, ok := wstring(e.body, 4); ok {
				found[iface] = true
			}
		case e.object == wlCallback && e.opcode == 0:
			return found, nil
		}
	}
}

// VirtualPointer is a bound zwlr_virtual_pointer_v1.
type VirtualPointer struct {
	conn    net.Conn
	version uint32
	now     func() time.Time

	mu     sync.Mutex
	closed bool
}

func (p *VirtualPointer) write(b ...[]byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return
	}
	for _, m := range b {
		if _, err := p.conn.Write(m); err != nil {
			p.closed = true
			p.conn.Close()
			return
		}
	}
}

func (p *VirtualPointer) stamp() uint32 { return uint32(p.now().UnixMilli()) }

// Move puts the pointer at x/y in the output layout's logical pixels;
// width/height are the layout's size.
func (p *VirtualPointer) Move(x, y, width, height float64) {
	w := math.Max(1, jsRound(width))
	h := math.Max(1, jsRound(height))
	cx := math.Min(w-1, math.Max(0, jsRound(x)))
	cy := math.Min(h-1, math.Max(0, jsRound(y)))
	p.write(wireMessage(pointerID, pointerMotionAbsolute, wu(p.stamp()), wu(uint32(cx)), wu(uint32(cy)), wu(uint32(w)), wu(uint32(h))),
		wireMessage(pointerID, pointerFrame))
}

// Button presses or lets go of a button (BtnLeft…).
func (p *VirtualPointer) Button(code uint32, pressed bool) {
	state := uint32(0)
	if pressed {
		state = 1
	}
	p.write(wireMessage(pointerID, pointerButton, wu(p.stamp()), wu(code), wu(state)), wireMessage(pointerID, pointerFrame))
}

// Scroll turns the wheel by pixels along each axis, positive = down/right.
func (p *VirtualPointer) Scroll(dx, dy float64) {
	var out [][]byte
	if p.version >= 2 {
		out = append(out, wireMessage(pointerID, pointerAxisSource, wu(0)))
	}
	if dy != 0 {
		out = append(out, wireMessage(pointerID, pointerAxis, wu(p.stamp()), wu(0), wf(dy)))
	}
	if dx != 0 {
		out = append(out, wireMessage(pointerID, pointerAxis, wu(p.stamp()), wu(1), wf(dx)))
	}
	p.write(append(out, wireMessage(pointerID, pointerFrame))...)
}

// Close hangs up.
func (p *VirtualPointer) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.closed {
		p.closed = true
		p.conn.Close()
	}
}

// Closed: the compositor hung up; connect again.
func (p *VirtualPointer) Closed() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.closed
}

// ErrNoVirtualPointer is a Wayland desktop without the protocol (GNOME,
// KDE): their screen and input come through the portal.
var ErrNoVirtualPointer = errors.New("This Wayland desktop has no virtual pointer (only wlroots compositors such as Sway and Hyprland do)")

// ConnectPointer connects and binds the virtual pointer.
func (w *Wayland) ConnectPointer(path string) (*VirtualPointer, error) {
	c, err := w.dial(path)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*VirtualPointer, error) { c.Close(); return nil, err }
	if err := w.hello(c); err != nil {
		return fail(err)
	}
	var name, version uint32
	found := false
	for {
		e, err := readEvent(c)
		if err != nil {
			return fail(err)
		}
		switch {
		case e.object == wlDisplay && e.opcode == 0:
			// wl_display.error(object, code, message)
			msg, _, _ := wstring(e.body, 8)
			return fail(errors.New("Wayland error: " + msg))
		case e.object == wlRegistry && e.opcode == 0:
			// wl_registry.global(name, interface, version)
			iface, next, ok := wstring(e.body, 4)
			if ok && iface == pointerManager && next+4 <= len(e.body) && len(e.body) >= 4 {
				name = binary.LittleEndian.Uint32(e.body)
				version = min(binary.LittleEndian.Uint32(e.body[next:]), 2)
				found = true
			}
		case e.object == wlCallback && e.opcode == 0:
			if !found {
				return fail(ErrNoVirtualPointer)
			}
			_ = c.SetDeadline(time.Time{})
			if _, err := c.Write(wireMessage(wlRegistry, registryBind, wu(name), ws(pointerManager), wu(version), wu(managerID))); err != nil {
				return fail(wireErr(err))
			}
			if _, err := c.Write(wireMessage(managerID, managerCreate, wu(0), wu(pointerID))); err != nil {
				return fail(wireErr(err))
			}
			now := w.Now
			if now == nil {
				now = time.Now
			}
			p := &VirtualPointer{conn: c, version: version, now: now}
			// Hung up when the compositor goes; what it says is not read.
			go func() {
				_, _ = io.Copy(io.Discard, c)
				p.Close()
			}()
			return p, nil
		}
	}
}

// Pointer pacing (screen-click.ts). Sent in the same instant (a motion, a
// press and a release one after another), a native Wayland app on KWin
// loses most of the clicks; with a moment after the motion and between
// press and release every tap lands.
const (
	ClickStep      = 20 * time.Millisecond
	DoubleClickGap = 30 * time.Millisecond
)

// ButtonCode is the Linux button for the phone's name of one.
func ButtonCode(button string) uint32 {
	switch button {
	case "right":
		return BtnRight
	case "middle":
		return BtnMiddle
	}
	return BtnLeft
}

// PointerSink is where PlayPointer plays: Move puts the pointer where the
// action happens.
type PointerSink struct {
	Move   func() error
	Button func(code uint32, pressed bool)
	Wait   func(time.Duration)
}

// PlayPointer plays one pointer action as a person's hand would: the
// pointer arrives, then the button goes down, then up, each a moment
// after the one before.
func PlayPointer(action string, button uint32, s PointerSink) error {
	if err := s.Move(); err != nil {
		return err
	}
	if action == "move" {
		return nil
	}
	s.Wait(ClickStep)
	click := func(code uint32) {
		s.Button(code, true)
		s.Wait(ClickStep)
		s.Button(code, false)
	}
	switch action {
	case "down":
		s.Button(button, true)
	case "up":
		s.Button(button, false)
	case "click":
		click(button)
	case "double":
		click(BtnLeft)
		s.Wait(DoubleClickGap)
		click(BtnLeft)
	case "right":
		click(BtnRight)
	case "middle":
		click(BtnMiddle)
	}
	return nil
}
