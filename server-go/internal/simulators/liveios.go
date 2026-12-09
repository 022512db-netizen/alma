package simulators

import (
	"bufio"
	"context"
	"encoding/binary"
	"io"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// driver is SimulatorDriver: one simulator behind the socket.
type driver interface {
	open(quality float64)
	// setQuality: the JPEG quality changed (the picture now goes through
	// H.264, or no longer does).
	setQuality(quality float64)
	input(msg *jsonx.Object)
	requestFrame()
	close()
}

// ---- orientation ----

// orientations is UIDeviceOrientation per simulator rather than per
// socket: the phone and the desktop watching one see it turned the same
// way. 1 portrait, 2 upside down, 3 landscape left, 4 landscape right.
var orientations = struct {
	sync.Mutex
	values    map[string]int
	listeners map[string]map[*iosDriver]bool
}{values: map[string]int{}, listeners: map[string]map[*iosDriver]bool{}}

var (
	turnLeft  = map[int]int{1: 3, 3: 2, 2: 4, 4: 1}
	turnRight = map[int]int{1: 4, 4: 2, 2: 3, 3: 1}
)

// nextOrientation is a quarter turn. iPhone apps never take upside down,
// so a phone turns on past it, as a real one does.
func nextOrientation(current int, dir, fam string) int {
	turn := turnRight
	if dir == "left" {
		turn = turnLeft
	}
	next, ok := turn[current]
	if !ok {
		next = 1
	}
	if next == 2 && fam == "iPhone" {
		return turn[next]
	}
	return next
}

func orientationOf(udid string) int {
	orientations.Lock()
	defer orientations.Unlock()
	if v, ok := orientations.values[udid]; ok {
		return v
	}
	return 1
}

func forgetOrientation(udid string) {
	orientations.Lock()
	delete(orientations.values, udid)
	orientations.Unlock()
}

func setOrientation(udid string, value int) {
	orientations.Lock()
	orientations.values[udid] = value
	var ds []*iosDriver
	for d := range orientations.listeners[udid] {
		ds = append(ds, d)
	}
	orientations.Unlock()
	for _, d := range ds {
		d.command(orientationMsg(value))
	}
}

func orientationMsg(value int) *jsonx.Object {
	m := toolCmd("orientation")
	m.Set("value", value)
	return m
}

// ---- SimTool ----

// toolProc is the spawned SimTool.
type toolProc struct {
	stdin  io.WriteCloser
	stdout io.Reader
	stderr io.Reader
	kill   func()
	// wait is the exit: its code, signaled when a signal ended it (code null).
	wait func() (code int, signaled bool)
}

// startProc spawns it (tests swap it).
var startProc = func(bin string, args, env []string) (*toolProc, error) {
	c := exec.Command(bin, args...)
	c.Env = env
	hideWindow(c)
	stdin, err := c.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := c.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := c.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := c.Start(); err != nil {
		return nil, err
	}
	return &toolProc{
		stdin: stdin, stdout: stdout, stderr: stderr,
		kill: func() { _ = terminate(c.Process) },
		wait: func() (int, bool) {
			_ = c.Wait()
			code := c.ProcessState.ExitCode()
			return code, code == -1
		},
	}, nil
}

// maxRecord bounds one SimTool record: past it the stream is not one.
const maxRecord = 64 << 20

// readRecords is SimTool's stdout: u32 length, u8 kind, then a frame (u16
// w, u16 h, JPEG) or a JSON event.
func readRecords(r io.Reader, onFrame func(jpeg []byte, w, h int), onEvent func(*jsonx.Object)) {
	br := bufio.NewReaderSize(r, 256<<10)
	var head [4]byte
	for {
		if _, err := io.ReadFull(br, head[:]); err != nil {
			return
		}
		n := binary.BigEndian.Uint32(head[:])
		if n > maxRecord {
			_, _ = io.Copy(io.Discard, br)
			return
		}
		rec := make([]byte, n)
		if _, err := io.ReadFull(br, rec); err != nil {
			return
		}
		if n == 0 {
			continue
		}
		kind, body := rec[0], rec[1:]
		switch {
		case kind == 1 && len(body) > 4:
			onFrame(body[4:], int(binary.BigEndian.Uint16(body)), int(binary.BigEndian.Uint16(body[2:])))
		case kind == 2:
			v, err := jsonx.Parse([]byte(jsonx.DecodeUTF8(body)))
			if err != nil {
				continue
			}
			if o, ok := jsonx.AsObject(v); ok {
				onEvent(o)
			}
		}
	}
}

// tool is one SimTool run: its stdin lines go out in order, as
// stdin.write queues them.
type tool struct {
	p     *toolProc
	lines chan []byte
	done  bool // under the driver's lock
}

// ---- the iOS driver ----

// events is what a driver tells the socket (SimulatorDriverEvents).
type events interface {
	onFrame(jpeg []byte, width, height int)
	onStatus(state string, errMsg *string)
	onViewport(width, height, pixelWidth, pixelHeight float64)
	onName(name string)
	onError(message string)
}

type iosDriver struct {
	udid string
	l    *Live
	ev   events

	mu        sync.Mutex
	closed    bool
	tool      *tool
	family    string
	lastError string
}

func newIOSDriver(udid string, l *Live, ev events) *iosDriver {
	d := &iosDriver{udid: udid, l: l, ev: ev, family: "other"}
	orientations.Lock()
	set := orientations.listeners[udid]
	if set == nil {
		set = map[*iosDriver]bool{}
		orientations.listeners[udid] = set
	}
	set[d] = true
	orientations.Unlock()
	return d
}

func str(s string) *string { return &s }

func toolCmd(t string) *jsonx.Object {
	m := jsonx.NewObject()
	m.Set("t", t)
	return m
}

// command is a line on SimTool's stdin (dropped with no SimTool running).
func (d *iosDriver) command(m *jsonx.Object) {
	line := append(jsonx.Marshal(m), '\n')
	d.mu.Lock()
	defer d.mu.Unlock()
	t := d.tool
	if t == nil || t.done {
		return
	}
	select {
	case t.lines <- line:
	default: // SimTool stopped reading: this one is dropped
	}
}

func (d *iosDriver) fail(err error) { d.ev.onError(err.Error()) }

func (d *iosDriver) open(quality float64) {
	go func() {
		if goos != "darwin" {
			d.ev.onStatus("error", str("iOS simulators run only on macOS"))
			return
		}
		devs, err := listIOSErr(context.Background())
		if err != nil {
			d.ev.onStatus("error", str(err.Error()))
			return
		}
		var dev *jsonx.Object
		for _, x := range devs {
			if x.obj.Val("udid") == d.udid {
				dev = x.obj
				break
			}
		}
		if dev == nil {
			d.ev.onStatus("error", str("No simulator with that UDID"))
			return
		}
		name, _ := dev.Val("name").(string)
		d.ev.onName(name)
		fam, _ := dev.Val("family").(string)
		d.mu.Lock()
		d.family = fam
		d.mu.Unlock()
		if dev.Val("state") != "Booted" {
			// A simulator boots upright.
			forgetOrientation(d.udid)
			d.ev.onStatus("booting", nil)
			if err := bootSimulator(context.Background(), d.udid); err != nil {
				d.ev.onStatus("error", str(err.Error()))
				return
			}
		}
		d.mu.Lock()
		closed := d.closed
		d.mu.Unlock()
		if !closed {
			d.startTool(quality)
		}
	}()
}

// bootSimulator boots headless (no Simulator.app window) and waits until
// it is up.
func bootSimulator(ctx context.Context, udid string) error {
	if _, err := simctl(ctx, 30*time.Second, "boot", udid); err != nil && !alreadyUp.MatchString(err.Error()) {
		return err
	}
	_, err := simctl(ctx, bootTimeout, "bootstatus", udid, "-b")
	return err
}

func formatNum(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

func (d *iosDriver) startTool(quality float64) {
	bin := ""
	if d.l.SimTool != nil {
		bin = d.l.SimTool()
	}
	if bin == "" {
		d.ev.onStatus("error", str("The SimTool helper is not available"))
		return
	}
	p, err := startProc(bin, []string{"serve", d.udid, strconv.Itoa(jpegMaxEdge), formatNum(quality), strconv.Itoa(maxFPS)}, simctlEnv())
	if err != nil {
		d.ev.onStatus("error", str(err.Error()))
		return
	}
	t := &tool{p: p, lines: make(chan []byte, 256)}
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		p.kill()
		go p.wait()
		return
	}
	d.tool = t
	d.mu.Unlock()
	go func() {
		defer p.stdin.Close()
		for line := range t.lines {
			if _, err := p.stdin.Write(line); err != nil {
				for range t.lines {
				}
				return
			}
		}
	}()
	// A new SimTool starts portrait: tell it how the simulator is turned.
	if turned := orientationOf(d.udid); turned != 1 {
		d.command(orientationMsg(turned))
	}
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := p.stderr.Read(buf)
			if n > 0 {
				d.l.logf("[simulator-live] SimTool: %s", strings.TrimSpace(string(buf[:n])))
			}
			if err != nil {
				return
			}
		}
	}()
	go func() {
		readRecords(p.stdout, func(jpeg []byte, w, h int) {
			if d.current(t) {
				d.ev.onFrame(jpeg, w, h)
			}
		}, func(e *jsonx.Object) {
			if d.current(t) {
				d.event(e)
			}
		})
		code, signaled := p.wait()
		d.exited(t, code, signaled)
	}()
}

func (d *iosDriver) current(t *tool) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.tool == t
}

// numberOf is Number(event[k]).
func numberOf(o *jsonx.Object, k string) float64 {
	v, has := o.Get(k)
	if !has {
		return math.NaN()
	}
	return jsonx.ToNumber(v)
}

func (d *iosDriver) event(e *jsonx.Object) {
	switch e.Val("type") {
	case "ready":
		if name, ok := e.Val("name").(string); ok {
			d.ev.onName(name)
		}
		d.ev.onStatus("live", nil)
	case "waiting":
		d.ev.onStatus("waiting", nil)
	case "size":
		d.ev.onViewport(numberOf(e, "width"), numberOf(e, "height"), numberOf(e, "pixelWidth"), numberOf(e, "pixelHeight"))
	case "gone":
		forgetOrientation(d.udid)
		d.ev.onStatus("gone", nil)
	case "error":
		msg := "SimTool failed"
		if m := e.Val("message"); jsonx.Truthy(m) {
			msg = jsonx.ToString(m)
		}
		d.mu.Lock()
		d.lastError = msg
		d.mu.Unlock()
		d.ev.onError(msg)
	}
}

// stopLocked ends a SimTool run's input and asks it to quit.
func (t *tool) stopLocked() {
	if !t.done {
		t.done = true
		close(t.lines)
	}
}

func (d *iosDriver) exited(t *tool, code int, signaled bool) {
	d.mu.Lock()
	t.stopLocked()
	if d.tool != t {
		d.mu.Unlock()
		return
	}
	d.tool = nil
	closed, last := d.closed, d.lastError
	d.mu.Unlock()
	if !closed && !signaled && code != 0 {
		if last == "" {
			last = "SimTool exited with " + strconv.Itoa(code)
		}
		d.ev.onStatus("error", &last)
	}
}

// setQuality is restartTool.
func (d *iosDriver) setQuality(quality float64) {
	d.mu.Lock()
	old := d.tool
	d.tool = nil
	if old != nil {
		old.stopLocked()
	}
	d.mu.Unlock()
	if old != nil {
		old.p.kill()
	}
	d.startTool(quality)
}

func (d *iosDriver) requestFrame() { d.command(toolCmd("frame")) }

// num is a client's number (0 when it is not a finite one).
func num(v any) float64 {
	if f, ok := v.(float64); ok && !math.IsNaN(f) && !math.IsInf(f, 0) {
		return f
	}
	return 0
}

func frac(v any) float64 { return math.Min(1, math.Max(0, num(v))) }

func phaseOf(v any) string {
	switch v {
	case "down", "up", "move":
		return v.(string)
	}
	return "press"
}

// modsOf is the HID modifier usages (224…231) in a client's mods.
func modsOf(v any) []any {
	out := []any{}
	if list, ok := v.([]any); ok {
		for _, m := range list {
			if f, ok := m.(float64); ok && f >= 224 && f <= 231 {
				out = append(out, f)
			}
		}
	}
	return out
}

var buttons = map[string]bool{"home": true, "lock": true, "side": true, "siri": true, "volumeUp": true, "volumeDown": true}

func (d *iosDriver) simctlAsync(input *string, args ...string) {
	go func() {
		if _, err := simctlRun(context.Background(), 30*time.Second, input, args...); err != nil {
			d.fail(err)
		}
	}()
}

func (d *iosDriver) input(msg *jsonx.Object) {
	switch msg.Val("type") {
	case "touch":
		m := toolCmd("touch")
		m.Set("phase", phaseOf(msg.Val("phase")))
		m.Set("x", frac(msg.Val("x")))
		m.Set("y", frac(msg.Val("y")))
		if _, ok := msg.Val("x2").(float64); ok {
			m.Set("x2", frac(msg.Val("x2")))
			m.Set("y2", frac(msg.Val("y2")))
		}
		d.command(m)
	case "button":
		name := "home"
		if v := msg.Val("name"); jsonx.Truthy(v) {
			name = jsonx.ToString(v)
		}
		if name == "switcher" {
			// Two quick presses of Home open the app switcher, as on a phone with a button.
			for range 2 {
				m := toolCmd("button")
				m.Set("name", "home")
				m.Set("phase", "press")
				d.command(m)
			}
		} else if buttons[name] {
			m := toolCmd("button")
			m.Set("name", name)
			m.Set("phase", phaseOf(msg.Val("phase")))
			d.command(m)
		}
	case "key":
		usage := num(msg.Val("usage"))
		if usage <= 0 || usage > 0xffff {
			return
		}
		m := toolCmd("key")
		m.Set("usage", usage)
		m.Set("phase", phaseOf(msg.Val("phase")))
		m.Set("mods", modsOf(msg.Val("mods")))
		d.command(m)
	case "text":
		text, ok := msg.Val("text").(string)
		if !ok || text == "" || len(utf16.Encode([]rune(text))) > textMaxChars {
			return
		}
		go func() {
			if _, err := simctlRun(context.Background(), 30*time.Second, &text, "pbcopy", d.udid); err != nil {
				d.fail(err)
				return
			}
			m := toolCmd("key")
			m.Set("usage", usageV)
			m.Set("phase", "press")
			m.Set("mods", []any{usageLeftGUI})
			d.command(m)
		}()
	case "appearance":
		if v, ok := msg.Val("value").(string); ok && (v == "light" || v == "dark") {
			d.simctlAsync(nil, "ui", d.udid, "appearance", v)
		}
	case "rotate":
		if dir, ok := msg.Val("dir").(string); ok && (dir == "left" || dir == "right") {
			d.mu.Lock()
			fam := d.family
			d.mu.Unlock()
			setOrientation(d.udid, nextOrientation(orientationOf(d.udid), dir, fam))
		}
	case "shake":
		// What Simulator.app's Device ▸ Shake posts.
		d.simctlAsync(nil, "notify_post", d.udid, "com.apple.UIKit.SimulatorShake")
	}
}

func (d *iosDriver) close() {
	d.mu.Lock()
	d.closed = true
	t := d.tool
	d.tool = nil
	if t != nil {
		t.stopLocked()
	}
	d.mu.Unlock()
	orientations.Lock()
	if set := orientations.listeners[d.udid]; set != nil {
		delete(set, d)
		if len(set) == 0 {
			delete(orientations.listeners, d.udid)
		}
	}
	orientations.Unlock()
	if t != nil {
		t.p.kill()
	}
}
