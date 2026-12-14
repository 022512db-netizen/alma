package app

// The display at the phone's shape (remote desktop, "Fit to phone
// screen"), on the bridge's side: the server asks for it with
//
//	server -> bridge : {t:'vdisplay', id, width, height}   (the phone's points; 0×0: take it away)
//	bridge -> server : {t:'vdisplay', id, displayId, x, y, width, height, scale}
//	                 | {t:'vdisplay', id, removed:true} | {t:'vdisplay', id, error}
//	server -> bridge : {t:'vdwindow', id, window}           (a window the phone's dock chose, onto the display)
//
// and it lives in a helper process (herdr.SlVDHelperMain, why there:
// sl_vdisplay_darwin.go), one at a time but for a moment at a new shape
// (slVDMgr). Taking it away waits until macOS shows it gone, so the
// server never captures, or lists, a display that is going.

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// The phone display's window moves reach this app's own windows on the
// main thread (herdr.SlVDOnMain): posted, never run from the caller's.
func init() {
	herdr.SlVDOnMain = func(f func()) { go mygo.RunOnMain(f) }
}

// slVDProc is one helper process.
type slVDProc interface {
	// Resize shows the display at the shape of a phone of w×h points, if
	// it has that mode (herdr.ErrSlVDShape if not).
	Resize(w, h float64) (herdr.SlVirtualDisplayInfo, error)
	// Close takes the display away and waits until the helper has gone.
	Close()
}

// slVDMgr holds the display and who asked for it. A shape the display has
// no mode for takes a new one in the other slot (herdr.SlVDBeside): the
// server is answered with it at once and moves its video over, and the
// old one goes a moment later, its windows moved onto the new one first.
type slVDMgr struct {
	// spawn starts a helper in slot for a phone of w×h points and answers
	// where its display is (fakes in tests, as the rest of these).
	spawn func(w, h float64, slot int) (slVDProc, herdr.SlVirtualDisplayInfo, error)
	// gone waits for display id to leave the Mac's display list, waking
	// the displays if it lingers.
	gone func(id uint32)
	// handOver moves the windows on display from onto display to.
	handOver func(from, to uint32)
	// snapshot and restore: where the Mac's windows were before the first
	// display came, put back once the last has gone.
	snapshot func() herdr.SlVDWindows
	restore  func(herdr.SlVDWindows)
	// bringFront makes the display hold a window filling it (the one on
	// it, else one from display from, the one before at another shape,
	// else the frontmost), run off the lock (it waits for the display to
	// come online), and only while the display is still the phone's.
	bringFront func(info herdr.SlVirtualDisplayInfo, from uint32)
	// moveOnto moves one window onto the display (off the lock) and reports whether it moved.
	moveOnto func(info herdr.SlVirtualDisplayInfo, wid uint32) bool
	// later runs f after the server has moved its video (the old
	// display's going).
	later func(f func())
	// watch keeps the person at the Mac clear of the display while it
	// stands (sl_vdlocal_darwin.go); the func it answers stops it.
	watch func(get func() (herdr.SlVirtualDisplayInfo, herdr.SlVDWindows, bool)) func()

	mu      sync.Mutex // one request at a time, in order
	owner   string
	proc    slVDProc
	info    herdr.SlVirtualDisplayInfo
	slot    int
	before  herdr.SlVDWindows
	old     *slVDOld // the one taken over from, still going
	unwatch func()
}

// slVDOld is a display a new shape took over from.
type slVDOld struct {
	proc slVDProc
	id   uint32
}

// slVDHandOverDelay: the server moves its video to the new display (a
// capture retarget, a few frames) before the old one goes.
const slVDHandOverDelay = 1500 * time.Millisecond

func newSlVDMgr() *slVDMgr {
	m := &slVDMgr{
		spawn:    slVDSpawn,
		gone:     slVDWaitGone,
		handOver: herdr.SlVDHandOver,
		snapshot: herdr.SlVDSnapshot,
		restore:  herdr.SlVDRestore,
		moveOnto: herdr.SlVDMoveOnto,
		later:    func(f func()) { time.AfterFunc(slVDHandOverDelay, f) },
		watch:    slVDWatchLocal,
	}
	m.bringFront = func(info herdr.SlVirtualDisplayInfo, from uint32) {
		go herdr.SlVDBringFront(info, from, func() bool { return m.showing(info.ID) })
	}
	return m
}

// showing says whether display id is the phone's display now.
func (m *slVDMgr) showing(id uint32) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.proc != nil && m.info.ID == id
}

// current is the display standing and where the Mac's windows were
// before it came (ok false: none).
func (m *slVDMgr) current() (herdr.SlVirtualDisplayInfo, herdr.SlVDWindows, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.info, m.before, m.proc != nil
}

// request answers one vdisplay message.
func (m *slVDMgr) request(id string, w, h float64) map[string]any {
	m.mu.Lock()
	defer m.mu.Unlock()
	reply := map[string]any{"t": "vdisplay", "id": id}
	if w <= 0 || h <= 0 {
		if m.owner == id || id == "*" {
			m.drop()
		}
		reply["removed"] = true
		return reply
	}
	if m.proc != nil && m.owner != id {
		// Transfer ownership to the new session (e.g. the same phone
		// reconnecting after a brief background drop) so an already-settled
		// display of matching shape or pre-registered scale mode is reused in
		// place instead of torn down and rebuilt.
		m.owner = id
	}
	if m.proc != nil {
		info, err := m.proc.Resize(w, h)
		if err == nil {
			m.info = info
			return m.answer(reply, info)
		}
		if !errors.Is(err, herdr.ErrSlVDShape) {
			// The display still stands at the old shape: still usable.
			log.Printf("[screen-live] phone display: resize: %v", err)
			return m.answer(reply, m.info)
		}
		// A shape it has no mode for: a new display takes over.
		m.finishOld(false) // its slot is the one the new display takes
		slot := (m.slot + 1) % herdr.SlVDSlots
		proc, info, err := m.spawn(w, h, slot)
		if err != nil {
			log.Printf("[screen-live] phone display: new shape: %v", err)
			return m.answer(reply, m.info)
		}
		old := &slVDOld{proc: m.proc, id: m.info.ID}
		m.old, m.proc, m.info, m.slot = old, proc, info, slot
		// The window the phone was on comes over at once, filling the new
		// display: the phone shows the new one as soon as it is answered,
		// and waiting for the hand-over left it the wallpaper meanwhile.
		m.bringFront(info, old.id)
		m.later(func() {
			m.mu.Lock()
			defer m.mu.Unlock()
			if m.old == old {
				m.finishOld(true)
			}
		})
		return m.answer(reply, info)
	}
	m.before = m.snapshot()
	proc, info, err := m.spawn(w, h, 0)
	if err != nil {
		log.Printf("[screen-live] phone display: %v", err)
		m.before = nil
		reply["error"] = err.Error()
		return reply
	}
	m.owner, m.proc, m.info, m.slot = id, proc, info, 0
	m.bringFront(info, 0)
	if m.watch != nil && m.unwatch == nil {
		m.unwatch = m.watch(m.current)
	}
	return m.answer(reply, info)
}

// window moves window wid onto id's display, when id has it: a window
// the phone's dock brought forward, which may lie on another display.
func (m *slVDMgr) window(id string, wid uint32) bool {
	m.mu.Lock()
	info, mine := m.info, m.proc != nil && m.owner == id
	m.mu.Unlock()
	if mine && wid != 0 && m.moveOnto != nil {
		return m.moveOnto(info, wid)
	}
	return false
}

func (m *slVDMgr) answer(reply map[string]any, i herdr.SlVirtualDisplayInfo) map[string]any {
	reply["displayId"] = i.ID
	reply["x"], reply["y"] = i.X, i.Y
	reply["width"], reply["height"] = i.Width, i.Height
	reply["scale"] = i.Scale
	return reply
}

// finishOld takes away the display a new shape took over from, its
// windows moved onto the one showing (m.mu held). recheck, unless another
// new display is about to take over from the one showing: once the old
// one has gone, the one showing is looked at again and made to hold a
// window filling it (none came over, or one came over at its old size,
// or the old one's going shuffled it).
func (m *slVDMgr) finishOld(recheck bool) {
	old := m.old
	if old == nil {
		return
	}
	m.old = nil
	if m.proc != nil {
		m.handOver(old.id, m.info.ID)
	}
	old.proc.Close()
	m.gone(old.id)
	if m.proc != nil && recheck {
		m.bringFront(m.info, 0)
	}
}

// drop takes the display away, and any it took over from; once they have
// gone the Mac's windows go back where they were (m.mu held).
func (m *slVDMgr) drop() {
	if m.proc == nil {
		return
	}
	proc, id := m.proc, m.info.ID
	m.owner, m.proc, m.info = "", nil, herdr.SlVirtualDisplayInfo{}
	if m.unwatch != nil {
		m.unwatch()
		m.unwatch = nil
	}
	m.finishOld(false) // m.proc nil: its windows go to the main display with the rest
	proc.Close()
	m.gone(id)
	m.restore(m.before)
	m.before = nil
}

// closeAll takes the display away whoever has it: the server's socket went.
func (m *slVDMgr) closeAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.drop()
}

// ---- The helper, for real ----

type slVDExec struct {
	cmd  *exec.Cmd
	in   io.WriteCloser
	done chan struct{}
	// lines: the helper's stdout, one reader for its life. A read that
	// gave up leaves its line to come later, so the helper is stale
	// after one (late: each answer would be taken for the next request's)
	// and the next shape takes a new one.
	lines chan slVDLine
	late  bool
}

type slVDLine struct {
	herdr.SlVirtualDisplayInfo
	Error string `json:"error"`
}

// slVDSpawn runs this binary as the helper (main.go).
func slVDSpawn(w, h float64, slot int) (slVDProc, herdr.SlVirtualDisplayInfo, error) {
	var none herdr.SlVirtualDisplayInfo
	if !herdr.SlVirtualDisplaysAvailable() {
		return nil, none, errors.New("unsupported: this Mac can't make a virtual display")
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, none, err
	}
	cmd := exec.Command(exe, herdr.SlVDHelperArg, strconv.FormatFloat(w, 'f', 1, 64), strconv.FormatFloat(h, 'f', 1, 64), strconv.Itoa(slot))
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, none, err
	}
	outPipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, none, err
	}
	if err := cmd.Start(); err != nil {
		return nil, none, err
	}
	p := &slVDExec{cmd: cmd, in: in, done: make(chan struct{}), lines: make(chan slVDLine, 4)}
	go p.readLines(bufio.NewScanner(outPipe))
	go func() { _ = cmd.Wait(); close(p.done) }()
	// Up to 6 s for its 2× mode, 8 more for the arrangement to hold (settle).
	info, err := p.read(18 * time.Second)
	if err != nil {
		p.Close()
		return nil, none, err
	}
	return p, info, nil
}

// readLines hands the helper's lines over until it ends.
func (p *slVDExec) readLines(sc *bufio.Scanner) {
	defer close(p.lines)
	for sc.Scan() {
		var l slVDLine
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
			l.Error = err.Error()
		}
		p.lines <- l
	}
}

// read takes the helper's next line.
func (p *slVDExec) read(limit time.Duration) (herdr.SlVirtualDisplayInfo, error) {
	t := time.NewTimer(limit)
	defer t.Stop()
	select {
	case l, ok := <-p.lines:
		if !ok {
			return herdr.SlVirtualDisplayInfo{}, errors.New("the virtual display's helper ended")
		}
		if l.Error != "" {
			return l.SlVirtualDisplayInfo, errors.New(l.Error)
		}
		return l.SlVirtualDisplayInfo, nil
	case <-t.C:
		p.late = true
		return herdr.SlVirtualDisplayInfo{}, errors.New("the virtual display's helper did not answer")
	}
}

func (p *slVDExec) Resize(w, h float64) (herdr.SlVirtualDisplayInfo, error) {
	if p.late {
		// Its answers would come one behind: a new helper takes over.
		return herdr.SlVirtualDisplayInfo{}, herdr.ErrSlVDShape
	}
	if _, err := fmt.Fprintf(p.in, "{\"w\":%g,\"h\":%g}\n", w, h); err != nil {
		return herdr.SlVirtualDisplayInfo{}, err
	}
	info, err := p.read(10 * time.Second)
	if err != nil && err.Error() == herdr.ErrSlVDShape.Error() {
		err = herdr.ErrSlVDShape
	}
	return info, err
}

// Close ends the helper's stdin: it moves the windows off the display,
// takes it away and exits (one that hangs is killed: its display goes
// with it).
func (p *slVDExec) Close() {
	_ = p.in.Close()
	select {
	case <-p.done:
	case <-time.After(6 * time.Second):
		_ = p.cmd.Process.Kill()
		<-p.done
	}
}

// slVDWaitGone waits until display id is off the Mac's list. Removal waits
// for the displays to be awake (sl_vdisplay_darwin.go): if it lingers, wake
// them, once, and wait again.
func slVDWaitGone(id uint32) {
	if id == 0 {
		return
	}
	wait := func(d time.Duration) bool {
		for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			if !herdr.SlVDOnline(id) {
				return true
			}
		}
		return !herdr.SlVDOnline(id)
	}
	if !wait(1500 * time.Millisecond) {
		herdr.SlVDWake()
		if !wait(3 * time.Second) {
			log.Printf("[screen-live] phone display %d: still listed after its helper went", id)
			return
		}
	}
	// A Mac with no display of its own had only this one: WindowServer
	// makes its placeholder again a moment later, and the windows go back
	// (SlVDRestore) onto that, not into no display at all.
	for end := time.Now().Add(3 * time.Second); !herdr.SlVDAnyOnline() && time.Now().Before(end); {
		time.Sleep(50 * time.Millisecond)
	}
}
