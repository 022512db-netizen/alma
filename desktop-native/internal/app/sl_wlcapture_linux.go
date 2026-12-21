//go:build linux

package app

// Pure-Go zero-CGO persistent Wayland display capture via
// zwlr_screencopy_manager_v1 (Hyprland, Sway, River, Labwc, Niri wlr bridge,
// Wayfire). Replaces the subprocess-per-frame `grim` JPEG loop with a single
// persistent Wayland socket + reusable memfd wl_shm buffer feeding
// herdr.Z4RGBAFrame directly into the WebRTC H.264 encoder at 30-60 FPS.
//
// On compositors without zwlr_screencopy_manager_v1 (GNOME, KDE) or when
// ALMA_NO_LINUX_NATIVE_CAPTURE=1, slwlListSources returns nil, nil and
// electron/screen-live.ts seamlessly keeps the existing screenshot pump. An
// X11 session has its own capture (sl_x11capture_linux.go).

import (
	"errors"
	"fmt"
	"image"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"golang.org/x/sys/unix"
)

const (
	slwlMaxFPS       = 60
	slwlDefaultFPS   = 30
	slwlPollDeadline = 250 * time.Millisecond
)

func init() {
	herdr.SlSetCapture(slLinuxStartCapture, slLinuxListSources, slLinuxMainDisplay)
}

func slwlDisabled() bool {
	return os.Getenv("ALMA_NO_LINUX_NATIVE_CAPTURE") == "1"
}

func slwlSocketPath() string {
	disp := os.Getenv("WAYLAND_DISPLAY")
	if disp == "" {
		return ""
	}
	if filepath.IsAbs(disp) {
		return disp
	}
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, disp)
}

type slwlOutput struct {
	globalName uint32
	version    uint32
	objID      uint32
	name       string
	width      int
	height     int
	scale      int
}

type slwlConn struct {
	uc         *net.UnixConn
	nextID     uint32
	freeIDs    []uint32
	readBuf    []byte
	scratch    []byte
	shmID      uint32
	mgrID      uint32
	mgrVer     uint32
	outputs    []*slwlOutput
	outputByID map[uint32]*slwlOutput
	outputByNm map[uint32]*slwlOutput
}

func slwlDial(timeout time.Duration) (*slwlConn, error) {
	if slwlDisabled() {
		return nil, errors.New("linux native capture disabled via ALMA_NO_LINUX_NATIVE_CAPTURE")
	}
	sock := slwlSocketPath()
	if sock == "" {
		return nil, errors.New("WAYLAND_DISPLAY not set")
	}
	d := net.Dialer{Timeout: timeout}
	raw, err := d.Dial("unix", sock)
	if err != nil {
		return nil, err
	}
	uc, ok := raw.(*net.UnixConn)
	if !ok {
		raw.Close()
		return nil, errors.New("wayland socket is not unix stream")
	}
	c := &slwlConn{
		uc:         uc,
		nextID:     2,
		scratch:    make([]byte, 4096),
		outputByID: map[uint32]*slwlOutput{},
		outputByNm: map[uint32]*slwlOutput{},
	}
	if err := c.discover(timeout); err != nil {
		c.close()
		return nil, err
	}
	return c, nil
}

func (c *slwlConn) close() {
	if c.uc != nil {
		_ = c.uc.Close()
		c.uc = nil
	}
}

func (c *slwlConn) allocID() uint32 {
	if n := len(c.freeIDs); n > 0 {
		id := c.freeIDs[n-1]
		c.freeIDs = c.freeIDs[:n-1]
		return id
	}
	id := c.nextID
	c.nextID++
	return id
}

func (c *slwlConn) send(obj uint32, opcode uint16, payload []byte, fd int) error {
	raw := wlEncodeMsg(obj, opcode, payload)
	if fd < 0 {
		for len(raw) > 0 {
			n, err := c.uc.Write(raw)
			if err != nil {
				return err
			}
			raw = raw[n:]
		}
		return nil
	}
	oob := unix.UnixRights(fd)
	n, oobn, err := c.uc.WriteMsgUnix(raw, oob, nil)
	if err != nil {
		return err
	}
	if oobn != len(oob) {
		return errors.New("wayland: short ancillary fd write")
	}
	for n < len(raw) {
		m, werr := c.uc.Write(raw[n:])
		if werr != nil {
			return werr
		}
		n += m
	}
	return nil
}

// nextMsg returns the next Wayland event message, or (msg, false, nil) on read
// deadline timeout so callers can poll stop/refresh without closing the socket.
func (c *slwlConn) nextMsg(deadline time.Time) (wlMsg, bool, error) {
	for {
		msg, consumed, ok, err := wlDecodeMsg(c.readBuf)
		if err != nil {
			return wlMsg{}, false, err
		}
		if ok {
			payload := append([]byte(nil), msg.payload...)
			msg.payload = payload
			copy(c.readBuf, c.readBuf[consumed:])
			c.readBuf = c.readBuf[:len(c.readBuf)-consumed]
			if msg.obj == wlDisplayID {
				switch msg.opcode {
				case wlDisplayEvError:
					eid, off, _ := wlReadU32(msg.payload, 0)
					code, off, _ := wlReadU32(msg.payload, off)
					text, _, _ := wlReadStr(msg.payload, off)
					return wlMsg{}, false, fmt.Errorf("wayland protocol error obj=%d code=%d: %s", eid, code, text)
				case wlDisplayEvDeleteID:
					if id, _, ok := wlReadU32(msg.payload, 0); ok && id >= 2 {
						c.freeIDs = append(c.freeIDs, id)
					}
					continue
				}
			}
			return msg, true, nil
		}
		_ = c.uc.SetReadDeadline(deadline)
		n, rerr := c.uc.Read(c.scratch)
		if n > 0 {
			c.readBuf = append(c.readBuf, c.scratch[:n]...)
			continue
		}
		if rerr != nil {
			if ne, ok := rerr.(net.Error); ok && ne.Timeout() {
				return wlMsg{}, false, nil
			}
			return wlMsg{}, false, rerr
		}
	}
}

func (c *slwlConn) roundtrip(timeout time.Duration, handle func(wlMsg)) error {
	cb := c.allocID()
	if err := c.send(wlDisplayID, wlDisplayReqSync, wlAppendU32(nil, cb), -1); err != nil {
		return err
	}
	deadline := time.Now().Add(timeout)
	for {
		msg, ok, err := c.nextMsg(deadline)
		if err != nil {
			return err
		}
		if !ok {
			return errors.New("wayland: roundtrip timed out")
		}
		if msg.obj == cb && msg.opcode == wlCallbackEvDone {
			return nil
		}
		if handle != nil {
			handle(msg)
		}
	}
}

func (c *slwlConn) discover(timeout time.Duration) error {
	regID := c.allocID()
	if err := c.send(wlDisplayID, wlDisplayReqGetRegistry, wlAppendU32(nil, regID), -1); err != nil {
		return err
	}
	bind := func(name uint32, iface string, ver uint32) (uint32, error) {
		id := c.allocID()
		var p []byte
		p = wlAppendU32(p, name)
		p = wlAppendStr(p, iface)
		p = wlAppendU32(p, ver)
		p = wlAppendU32(p, id)
		return id, c.send(regID, wlRegistryReqBind, p, -1)
	}
	var bindErr error
	err := c.roundtrip(timeout, func(m wlMsg) {
		if bindErr != nil || m.obj != regID || m.opcode != wlRegistryEvGlobal {
			return
		}
		name, off, ok := wlReadU32(m.payload, 0)
		if !ok {
			return
		}
		iface, off, ok := wlReadStr(m.payload, off)
		if !ok {
			return
		}
		ver, _, ok := wlReadU32(m.payload, off)
		if !ok {
			return
		}
		switch iface {
		case "wl_shm":
			if c.shmID == 0 {
				c.shmID, bindErr = bind(name, iface, 1)
			}
		case "zwlr_screencopy_manager_v1":
			if c.mgrID == 0 {
				useVer := min(ver, 3)
				c.mgrVer = useVer
				c.mgrID, bindErr = bind(name, iface, useVer)
			}
		case "wl_output":
			useVer := min(ver, 4)
			oid, berr := bind(name, iface, useVer)
			if berr != nil {
				bindErr = berr
				return
			}
			out := &slwlOutput{globalName: name, version: useVer, objID: oid, scale: 1}
			c.outputs = append(c.outputs, out)
			c.outputByID[oid] = out
			c.outputByNm[name] = out
		}
	})
	if err != nil {
		return err
	}
	if bindErr != nil {
		return bindErr
	}
	if c.shmID == 0 || c.mgrID == 0 || len(c.outputs) == 0 {
		return errors.New("wayland: zwlr_screencopy_manager_v1 or outputs unavailable")
	}
	// Second roundtrip collects wl_output mode/name/scale events.
	return c.roundtrip(timeout, func(m wlMsg) {
		out := c.outputByID[m.obj]
		if out == nil {
			return
		}
		switch m.opcode {
		case wlOutputEvMode:
			flags, off, ok := wlReadU32(m.payload, 0)
			if !ok {
				return
			}
			w, off, ok := wlReadI32(m.payload, off)
			if !ok {
				return
			}
			h, _, ok := wlReadI32(m.payload, off)
			if !ok {
				return
			}
			// WL_OUTPUT_MODE_CURRENT = 1
			if flags&1 != 0 || (out.width == 0 && out.height == 0) {
				out.width, out.height = int(w), int(h)
			}
		case wlOutputEvScale:
			if s, _, ok := wlReadI32(m.payload, 0); ok && s > 0 {
				out.scale = int(s)
			}
		case wlOutputEvName:
			if name, _, ok := wlReadStr(m.payload, 0); ok {
				out.name = name
			}
		}
	})
}

func (c *slwlConn) pickOutput(displayID uint32) *slwlOutput {
	if displayID != 0 {
		if out := c.outputByNm[displayID]; out != nil {
			return out
		}
	}
	if len(c.outputs) > 0 {
		return c.outputs[0]
	}
	return nil
}

type slwlSHM struct {
	fd     int
	data   []byte
	poolID uint32
	bufID  uint32
	w, h   int
	stride int
	format uint32
}

func (s *slwlSHM) free(c *slwlConn) {
	if c != nil && c.uc != nil {
		if s.bufID != 0 {
			_ = c.send(s.bufID, wlBufferReqDestroy, nil, -1)
		}
		if s.poolID != 0 {
			_ = c.send(s.poolID, wlShmPoolReqDestroy, nil, -1)
		}
	}
	if s.data != nil {
		_ = unix.Munmap(s.data)
	}
	if s.fd > 0 {
		_ = unix.Close(s.fd)
	}
	*s = slwlSHM{}
}

func (s *slwlSHM) ensure(c *slwlConn, w, h, stride int, format uint32) error {
	if s.bufID != 0 && s.w == w && s.h == h && s.stride == stride && s.format == format {
		return nil
	}
	s.free(c)
	size := stride * h
	if size <= 0 {
		return errors.New("wayland: invalid shm buffer size")
	}
	fd, err := unix.MemfdCreate("alma-wl-screencopy", unix.MFD_CLOEXEC)
	if err != nil {
		return err
	}
	if err := unix.Ftruncate(fd, int64(size)); err != nil {
		_ = unix.Close(fd)
		return err
	}
	data, err := unix.Mmap(fd, 0, size, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED)
	if err != nil {
		_ = unix.Close(fd)
		return err
	}
	poolID := c.allocID()
	var pp []byte
	pp = wlAppendU32(pp, poolID)
	pp = wlAppendI32(pp, int32(size))
	if err := c.send(c.shmID, wlShmReqCreatePool, pp, fd); err != nil {
		_ = unix.Munmap(data)
		_ = unix.Close(fd)
		return err
	}
	bufID := c.allocID()
	var bp []byte
	bp = wlAppendU32(bp, bufID)
	bp = wlAppendI32(bp, 0) // offset
	bp = wlAppendI32(bp, int32(w))
	bp = wlAppendI32(bp, int32(h))
	bp = wlAppendI32(bp, int32(stride))
	bp = wlAppendU32(bp, format)
	if err := c.send(poolID, wlShmPoolReqCreateBuffer, bp, -1); err != nil {
		_ = c.send(poolID, wlShmPoolReqDestroy, nil, -1)
		_ = unix.Munmap(data)
		_ = unix.Close(fd)
		return err
	}
	s.fd, s.data, s.poolID, s.bufID = fd, data, poolID, bufID
	s.w, s.h, s.stride, s.format = w, h, stride, format
	return nil
}

type slwlCapture struct {
	mu         sync.Mutex
	displayID  uint32
	maxW, maxH int
	fps        int
	hideCursor bool
	w, h       int
	last       time.Time
	video      func(herdr.Z4NativeFrame)
	pool       []*image.RGBA

	refresh chan struct{}
	first   chan error
	stop    chan struct{}
	done    chan struct{}
	once    sync.Once
}

func slwlStartCapture(o herdr.SlCaptureOptions) (herdr.SlCapture, error) {
	if slwlDisabled() {
		return nil, errors.New("linux native capture disabled")
	}
	if o.WindowID != 0 {
		return nil, errors.New("single-window video capture is not supported on Linux Wayland")
	}
	if o.Video == nil {
		return nil, errors.New("no picture sink")
	}
	conn, err := slwlDial(2 * time.Second)
	if err != nil {
		return nil, err
	}
	out := conn.pickOutput(o.DisplayID)
	if out == nil {
		conn.close()
		return nil, herdr.ErrSlSourceGone
	}
	fps := o.FPS
	if fps <= 0 {
		fps = slwlDefaultFPS
	}
	if fps > slwlMaxFPS {
		fps = slwlMaxFPS
	}
	w, h := out.width, out.height
	if w <= 0 || h <= 0 {
		w, h = 1920, 1080
	}
	fitW, fitH := herdr.SlFit(float64(w), float64(h), o.MaxW, o.MaxH)
	c := &slwlCapture{
		displayID:  out.globalName,
		maxW:       o.MaxW,
		maxH:       o.MaxH,
		fps:        fps,
		hideCursor: o.HideCursor,
		w:          fitW,
		h:          fitH,
		last:       time.Now(),
		video:      o.Video,
		refresh:    make(chan struct{}, 1),
		first:      make(chan error, 1),
		stop:       make(chan struct{}),
		done:       make(chan struct{}),
	}
	go c.run(conn, out, o.Stopped)
	select {
	case err = <-c.first:
	case <-time.After(3 * time.Second):
		err = errors.New("wayland screencopy gave no picture")
	}
	if err != nil {
		c.Stop()
		return nil, err
	}
	return c, nil
}

func (c *slwlCapture) Size() (int, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.w, c.h
}

func (c *slwlCapture) Audio() bool { return false }

func (c *slwlCapture) Stop() {
	c.once.Do(func() { close(c.stop) })
	<-c.done
}

func (c *slwlCapture) Reconfigure(maxW, maxH, fps, _, _ int) error {
	c.mu.Lock()
	if maxW > 0 && maxH > 0 {
		c.maxW, c.maxH = maxW, maxH
	}
	if fps > 0 {
		if fps > slwlMaxFPS {
			fps = slwlMaxFPS
		}
		c.fps = fps
	}
	c.mu.Unlock()
	return c.Refresh()
}

func (c *slwlCapture) Refresh() error {
	select {
	case c.refresh <- struct{}{}:
	default:
	}
	return nil
}

func (c *slwlCapture) SetCursorHidden(hidden bool) error {
	c.mu.Lock()
	c.hideCursor = hidden
	c.mu.Unlock()
	return c.Refresh()
}

func (c *slwlCapture) LastSample() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.last
}

func (c *slwlCapture) frame(w, h int) *herdr.Z4RGBAFrame {
	c.mu.Lock()
	var img *image.RGBA
	for len(c.pool) > 0 && img == nil {
		p := c.pool[len(c.pool)-1]
		c.pool = c.pool[:len(c.pool)-1]
		if p.Rect.Dx() == w && p.Rect.Dy() == h {
			img = p
		}
	}
	c.mu.Unlock()
	if img == nil {
		img = image.NewRGBA(image.Rect(0, 0, w, h))
	}
	return herdr.NewZ4RGBAFrame(img, func(f *herdr.Z4RGBAFrame) {
		c.mu.Lock()
		if len(c.pool) < 3 && f.Img.Rect.Dx() == c.w && f.Img.Rect.Dy() == c.h {
			c.pool = append(c.pool, f.Img)
		}
		c.mu.Unlock()
	})
}

func (c *slwlCapture) isStopped() bool {
	select {
	case <-c.stop:
		return true
	default:
		return false
	}
}

func (c *slwlCapture) takeRefresh() bool {
	select {
	case <-c.refresh:
		return true
	default:
		return false
	}
}

type slwlBufOffer struct {
	valid  bool
	format uint32
	w, h   int
	stride int
}

func (c *slwlCapture) grabOne(conn *slwlConn, out *slwlOutput, shm *slwlSHM, overlayCursor bool, waitDamage bool) (yInvert bool, abortedRefresh bool, err error) {
	frameID := conn.allocID()
	var cp []byte
	cp = wlAppendU32(cp, frameID)
	if overlayCursor {
		cp = wlAppendI32(cp, 1)
	} else {
		cp = wlAppendI32(cp, 0)
	}
	cp = wlAppendU32(cp, out.objID)
	if err := conn.send(conn.mgrID, wlScreencopyMgrReqCaptureOutput, cp, -1); err != nil {
		return false, false, err
	}
	defer func() {
		_ = conn.send(frameID, wlScreencopyFrameReqDestroy, nil, -1)
	}()

	var best slwlBufOffer
	copied := false
	sendCopy := func() error {
		if !best.valid {
			return errors.New("wayland: compositor offered no supported wl_shm format")
		}
		if err := shm.ensure(conn, best.w, best.h, best.stride, best.format); err != nil {
			return err
		}
		op := wlScreencopyFrameReqCopy
		if waitDamage && conn.mgrVer >= 2 {
			op = wlScreencopyFrameReqCopyWithDamage
		}
		copied = true
		return conn.send(frameID, op, wlAppendU32(nil, shm.bufID), -1)
	}

	var flags uint32
	started := time.Now()
	for {
		if c.isStopped() {
			return false, false, errors.New("stopped")
		}
		if copied && waitDamage && c.takeRefresh() {
			return false, true, nil
		}
		msg, ok, err := conn.nextMsg(time.Now().Add(slwlPollDeadline))
		if err != nil {
			return false, false, err
		}
		if !ok {
			if copied && waitDamage {
				// Still screen under copy_with_damage: keep watchdog clock fresh.
				c.mu.Lock()
				c.last = time.Now()
				c.mu.Unlock()
				continue
			}
			if time.Since(started) > 3*time.Second {
				return false, false, errors.New("wayland screencopy frame timed out")
			}
			continue
		}
		if msg.obj != frameID {
			continue
		}
		switch msg.opcode {
		case wlScreencopyFrameEvBuffer:
			fmtCode, off, ok1 := wlReadU32(msg.payload, 0)
			w, off, ok2 := wlReadU32(msg.payload, off)
			h, off, ok3 := wlReadU32(msg.payload, off)
			stride, _, ok4 := wlReadU32(msg.payload, off)
			if ok1 && ok2 && ok3 && ok4 && wlShmFormatSupported(fmtCode) {
				if !best.valid || wlShmFormatRank(fmtCode) > wlShmFormatRank(best.format) {
					best = slwlBufOffer{valid: true, format: fmtCode, w: int(w), h: int(h), stride: int(stride)}
				}
			}
			if conn.mgrVer < 3 && !copied && best.valid {
				if err := sendCopy(); err != nil {
					return false, false, err
				}
			}
		case wlScreencopyFrameEvBufferDone:
			if !copied {
				if err := sendCopy(); err != nil {
					return false, false, err
				}
			}
		case wlScreencopyFrameEvFlags:
			if f, _, ok := wlReadU32(msg.payload, 0); ok {
				flags = f
			}
		case wlScreencopyFrameEvReady:
			return flags&wlScreencopyFlagYInvert != 0, false, nil
		case wlScreencopyFrameEvFailed:
			return false, false, errors.New("wayland screencopy frame failed")
		}
	}
}

func (c *slwlCapture) run(conn *slwlConn, out *slwlOutput, stopped func(error)) {
	defer close(c.done)
	var shm slwlSHM
	defer func() {
		shm.free(conn)
		conn.close()
	}()

	var prev []byte
	sentFirst := false
	signalFirst := func(err error) {
		if !sentFirst {
			sentFirst = true
			c.first <- err
		}
	}

	var stopErr error
	force := true
	for !c.isStopped() {
		t0 := time.Now()
		if c.takeRefresh() {
			force = true
		}
		c.mu.Lock()
		maxW, maxH, fps, hideCursor := c.maxW, c.maxH, c.fps, c.hideCursor
		c.mu.Unlock()
		if fps <= 0 {
			fps = slwlDefaultFPS
		}
		yInv, abortedRefresh, err := c.grabOne(conn, out, &shm, !hideCursor, !force && sentFirst)
		if abortedRefresh {
			force = true
			continue
		}
		if err != nil {
			if c.isStopped() {
				break
			}
			stopErr = err
			signalFirst(err)
			break
		}
		now := time.Now()
		dstW, dstH := herdr.SlFit(float64(shm.w), float64(shm.h), maxW, maxH)
		c.mu.Lock()
		c.w, c.h, c.last = dstW, dstH, now
		c.mu.Unlock()

		f := c.frame(dstW, dstH)
		if !slwlBlitToRGBA(f.Img.Pix, dstW, dstH, shm.data, shm.w, shm.h, shm.stride, shm.format, yInv) {
			f.Release()
			stopErr = errors.New("wayland screencopy pixel conversion failed")
			signalFirst(stopErr)
			break
		}
		unchanged := !force && len(prev) == len(f.Img.Pix) && slwlSameBytes(prev, f.Img.Pix)
		if unchanged {
			f.Release()
		} else {
			if len(prev) != len(f.Img.Pix) {
				prev = make([]byte, len(f.Img.Pix))
			}
			copy(prev, f.Img.Pix)
			force = false
			signalFirst(nil)
			c.video(f)
			f.Release()
		}

		period := time.Second / time.Duration(fps)
		wait := period - time.Since(t0)
		if wait > 0 {
			timer := time.NewTimer(wait)
			select {
			case <-c.stop:
				timer.Stop()
				return
			case <-c.refresh:
				timer.Stop()
				force = true
			case <-timer.C:
			}
		}
	}
	if !c.isStopped() && stopped != nil && stopErr != nil {
		stopped(stopErr)
	}
}

func slwlListSources(screens, _ bool) ([]herdr.SlSource, error) {
	if !screens || slwlDisabled() {
		return nil, nil
	}
	conn, err := slwlDial(500 * time.Millisecond)
	if err != nil {
		// Not Wayland or compositor lacks zwlr_screencopy_manager_v1:
		// returning nil, nil lets electron/screen-live.ts keep grim/portal/X11.
		return nil, nil
	}
	defer conn.close()
	out := make([]herdr.SlSource, 0, len(conn.outputs))
	for i, o := range conn.outputs {
		id := strconv.FormatUint(uint64(o.globalName), 10)
		name := o.name
		if name == "" {
			name = "Display " + strconv.Itoa(i+1)
		}
		if o.width > 0 && o.height > 0 {
			name = fmt.Sprintf("%s (%d×%d)", name, o.width, o.height)
		}
		out = append(out, herdr.SlSource{
			ID:        "screen:" + id + ":0",
			Name:      name,
			DisplayID: id,
		})
	}
	return out, nil
}

func slwlMainDisplay() uint32 {
	if slwlDisabled() {
		return 0
	}
	conn, err := slwlDial(300 * time.Millisecond)
	if err != nil {
		return 0
	}
	defer conn.close()
	if len(conn.outputs) == 0 {
		return 0
	}
	return conn.outputs[0].globalName
}
