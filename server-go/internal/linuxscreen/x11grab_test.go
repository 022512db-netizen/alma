package linuxscreen

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"image/jpeg"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// No test here reaches a real X server or reads the real ~/.Xauthority:
// the server is fakeX on a net.Pipe, the cookie file is in t.TempDir.

var xCookie = []byte{0x00, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88, 0x99, 0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff}

func xauthEntry(family uint16, address, number, name string, data []byte) []byte {
	var b []byte
	b = binary.BigEndian.AppendUint16(b, family)
	for _, f := range [][]byte{[]byte(address), []byte(number), []byte(name), data} {
		b = binary.BigEndian.AppendUint16(b, uint16(len(f)))
		b = append(b, f...)
	}
	return b
}

// xPixel is what fakeX has at (x, y): red = x, green = y, blue 0x80.
func xPixel(x, y int) [3]byte { return [3]byte{byte(x), byte(y), 0x80} }

type fakeMon struct {
	name                string
	x, y, width, height int
	primary             bool
}

type getImg struct{ x, y, width, height, format int }

// fakeX is just enough of an X server: setup, GetGeometry, GetImage (depth
// 24, 32 bpp, LSBFirst; BadMatch past the root's edge), QueryExtension,
// RandR 1.6, GetAtomName. width and height may change while connected.
type fakeX struct {
	mu            sync.Mutex
	width, height int
	cookie        []byte
	randr         bool
	monitors      []fakeMon
	silent        bool
	xwayland      bool
	black         bool
	getImages     []getImg
}

func (f *fakeX) size() (int, int) { f.mu.Lock(); defer f.mu.Unlock(); return f.width, f.height }

func (f *fakeX) resize(w, h int) { f.mu.Lock(); f.width, f.height = w, h; f.mu.Unlock() }

func (f *fakeX) images() []getImg {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]getImg(nil), f.getImages...)
}

// opts reaches the fake the way OpenX11Grabber does a real server:
// display :7 on host "box", its cookie in an Xauthority file.
func (f *fakeX) opts(t *testing.T) X11Options {
	auth := filepath.Join(t.TempDir(), "Xauthority")
	file := append(xauthEntry(256, "otherhost", "0", mitCookie, bytes.Repeat([]byte{1}, 16)), xauthEntry(256, "box", "7", mitCookie, xCookie)...)
	if err := os.WriteFile(auth, file, 0o600); err != nil {
		t.Fatal(err)
	}
	return X11Options{
		Display: ":7", Xauthority: auth, Hostname: "box",
		Getenv: func(string) string { return "" }, Home: t.TempDir(),
		Dial: func(d XDisplayName) (net.Conn, error) {
			if d != (XDisplayName{Display: 7}) {
				t.Errorf("dialled %+v", d)
			}
			client, server := net.Pipe()
			t.Cleanup(func() { server.Close() })
			go f.serve(server)
			return client, nil
		},
	}
}

func (f *fakeX) serve(c net.Conn) {
	defer c.Close()
	le := binary.LittleEndian
	head := make([]byte, 12)
	if _, err := io.ReadFull(c, head); err != nil {
		return
	}
	nameLen, dataLen := int(le.Uint16(head[6:])), int(le.Uint16(head[8:]))
	rest := make([]byte, nameLen+xpad4(nameLen)+dataLen+xpad4(dataLen))
	if _, err := io.ReadFull(c, rest); err != nil {
		return
	}
	if f.silent {
		io.Copy(io.Discard, c)
		return
	}
	name := string(rest[:nameLen])
	data := rest[nameLen+xpad4(nameLen) : nameLen+xpad4(nameLen)+dataLen]
	if f.cookie != nil && (name != mitCookie || !bytes.Equal(data, f.cookie)) {
		reason := "Authorization required, but no authorization protocol specified"
		r := make([]byte, 8+len(reason)+xpad4(len(reason)))
		r[1] = byte(len(reason))
		le.PutUint16(r[2:], 11)
		le.PutUint16(r[6:], uint16((len(reason)+xpad4(len(reason)))/4))
		copy(r[8:], reason)
		c.Write(r)
		return
	}
	w, h := f.size()
	vendor := "Fake"
	body := make([]byte, 32+len(vendor)+8+40+8+24)
	le.PutUint16(body[16:], uint16(len(vendor))) // offset 24 of the reply
	le.PutUint16(body[18:], 65535)
	body[20], body[21], body[22] = 1, 1, 0 // screens, formats, LSBFirst
	copy(body[32:], vendor)
	at := 32 + len(vendor)
	body[at], body[at+1], body[at+2] = 24, 32, 32
	at += 8
	le.PutUint32(body[at:], 0x1e1) // root
	le.PutUint16(body[at+20:], uint16(w))
	le.PutUint16(body[at+22:], uint16(h))
	le.PutUint32(body[at+32:], 0x21) // root visual
	body[at+38], body[at+39] = 24, 1
	at += 40
	body[at] = 24
	le.PutUint16(body[at+2:], 1)
	at += 8
	le.PutUint32(body[at:], 0x21)
	body[at+4] = 4 // TrueColor
	le.PutUint32(body[at+8:], 0xff0000)
	le.PutUint32(body[at+12:], 0xff00)
	le.PutUint32(body[at+16:], 0xff)
	sh := make([]byte, 8)
	sh[0] = 1
	le.PutUint16(sh[2:], 11)
	le.PutUint16(sh[6:], uint16(len(body)/4))
	if _, err := c.Write(append(sh, body...)); err != nil {
		return
	}

	seq := uint16(0)
	reply := func(b []byte, extra []byte) {
		out := make([]byte, 32+len(extra))
		copy(out, b)
		out[0] = 1
		le.PutUint16(out[2:], seq)
		le.PutUint32(out[4:], uint32(len(extra)/4))
		copy(out[32:], extra)
		c.Write(out)
	}
	rh := make([]byte, 4)
	for {
		if _, err := io.ReadFull(c, rh); err != nil {
			return
		}
		req := make([]byte, int(le.Uint16(rh[2:]))*4)
		copy(req, rh)
		if _, err := io.ReadFull(c, req[4:]); err != nil {
			return
		}
		seq++
		op := req[0]
		xError := func(code byte) {
			e := make([]byte, 32)
			e[1] = code
			le.PutUint16(e[2:], seq)
			e[10] = op
			c.Write(e)
		}
		w, h := f.size()
		switch {
		case op == 14:
			b := make([]byte, 24)
			b[1] = 24
			le.PutUint32(b[8:], le.Uint32(req[4:]))
			le.PutUint16(b[16:], uint16(w))
			le.PutUint16(b[18:], uint16(h))
			reply(b, nil)
		case op == 73:
			x, y := int(int16(le.Uint16(req[8:]))), int(int16(le.Uint16(req[10:])))
			gw, gh := int(le.Uint16(req[12:])), int(le.Uint16(req[14:]))
			f.mu.Lock()
			f.getImages = append(f.getImages, getImg{x, y, gw, gh, int(req[1])})
			f.mu.Unlock()
			if x < 0 || y < 0 || x+gw > w || y+gh > h {
				xError(8) // BadMatch
				continue
			}
			px := make([]byte, gw*gh*4)
			for j := range gh {
				for i := range gw {
					p := xPixel(x+i, y+j)
					if f.black {
						p = [3]byte{byte((x + i) % 9), byte((y + j) % 9), 4}
					}
					o := (j*gw + i) * 4
					px[o], px[o+1], px[o+2] = p[2], p[1], p[0]
				}
			}
			b := make([]byte, 8)
			b[1] = 24
			reply(b, px)
		case op == 98:
			name := string(req[8 : 8+int(le.Uint16(req[4:]))])
			b := make([]byte, 12)
			if name == "RANDR" && f.randr {
				b[8], b[9] = 1, 140
			} else if name == "XWAYLAND" && f.xwayland {
				b[8], b[9] = 1, 141
			}
			reply(b, nil)
		case op == 140 && req[1] == 0:
			b := make([]byte, 16)
			le.PutUint32(b[8:], 1)
			le.PutUint32(b[12:], 6)
			reply(b, nil)
		case op == 140 && req[1] == 42:
			b := make([]byte, 20)
			le.PutUint32(b[12:], uint32(len(f.monitors)))
			le.PutUint32(b[16:], uint32(len(f.monitors)))
			extra := make([]byte, len(f.monitors)*28)
			for i, m := range f.monitors {
				at := i * 28
				le.PutUint32(extra[at:], uint32(300+i))
				if m.primary {
					extra[at+4] = 1
				}
				le.PutUint16(extra[at+6:], 1)
				le.PutUint16(extra[at+8:], uint16(int16(m.x)))
				le.PutUint16(extra[at+10:], uint16(int16(m.y)))
				le.PutUint16(extra[at+12:], uint16(m.width))
				le.PutUint16(extra[at+14:], uint16(m.height))
				le.PutUint32(extra[at+24:], uint32(0x50+i))
			}
			reply(b, extra)
		case op == 17:
			atom := int(le.Uint32(req[4:]))
			name := ""
			if i := atom - 300; i >= 0 && i < len(f.monitors) {
				name = f.monitors[i].name
			}
			b := make([]byte, 10)
			le.PutUint16(b[8:], uint16(len(name)))
			reply(b, append([]byte(name), make([]byte, xpad4(len(name)))...))
		default:
			xError(1) // BadRequest
		}
	}
}

func openFake(t *testing.T, f *fakeX) *X11Grabber {
	t.Helper()
	x, err := OpenX11Grabber(f.opts(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(x.Close)
	return x
}

func TestG202dDisplayNames(t *testing.T) {
	for _, c := range []struct {
		in   string
		want XDisplayName
		ok   bool
	}{
		{":0", XDisplayName{Display: 0}, true},
		{":10.1", XDisplayName{Display: 10, Screen: 1}, true},
		{"localhost:10.0", XDisplayName{Host: "localhost", Display: 10}, true},
		{"unix:2", XDisplayName{Host: "unix", Display: 2}, true},
		{" :3 ", XDisplayName{Display: 3}, true},
		{"[::1]:4.0", XDisplayName{}, false},
		{"wayland-0", XDisplayName{}, false},
		{"", XDisplayName{}, false},
	} {
		if got, ok := ParseXDisplay(c.in); ok != c.ok || got != c.want {
			t.Errorf("%q: %+v %v", c.in, got, ok)
		}
	}
}

func TestG202dXauthority(t *testing.T) {
	file := bytes.Join([][]byte{
		xauthEntry(256, "box", "1", mitCookie, bytes.Repeat([]byte{1}, 16)),
		xauthEntry(256, "box", "0", "XDM-AUTHORIZATION-1", bytes.Repeat([]byte{2}, 16)),
		xauthEntry(256, "oldname", "0", mitCookie, bytes.Repeat([]byte{3}, 16)),
		xauthEntry(256, "box", "0", mitCookie, xCookie),
	}, nil)
	entries := ParseXauthority(file)
	if len(entries) != 4 {
		t.Fatal(len(entries))
	}
	d0 := XDisplayName{Display: 0}
	if got := PickXauthCookie(entries, d0, "box"); !bytes.Equal(got, xCookie) {
		t.Fatal(got)
	}
	// The hostname changed since the login: the local entry still serves.
	if got := PickXauthCookie(entries, d0, "renamed"); !bytes.Equal(got, bytes.Repeat([]byte{3}, 16)) {
		t.Fatal(got)
	}
	if got := PickXauthCookie(entries, XDisplayName{Display: 5}, "box"); got != nil {
		t.Fatal(got)
	}
	// GDM's file: one wildcard entry for any display.
	gdm := ParseXauthority(xauthEntry(65535, "", "", mitCookie, xCookie))
	if got := PickXauthCookie(gdm, d0, "box"); !bytes.Equal(got, xCookie) {
		t.Fatal(got)
	}
	// A TCP display: its IPv4 entry; a torn file keeps what it read whole.
	tcp := ParseXauthority(append(xauthEntry(0, "\x0a\x00\x00\x02", "3", mitCookie, xCookie), 0, 1, 0))
	if got := PickXauthCookie(tcp, XDisplayName{Host: "10.0.0.2", Display: 3}, "box"); len(tcp) != 1 || !bytes.Equal(got, xCookie) {
		t.Fatal(tcp, got)
	}
	if got := PickXauthCookie(tcp, XDisplayName{Host: "10.0.0.9", Display: 3}, "box"); got != nil {
		t.Fatal(got)
	}
}

func TestG202dRequests(t *testing.T) {
	s := xSetupRequest(xCookie)
	if want := []byte{0x6c, 0, 11, 0, 0, 0, 18, 0, 16, 0, 0, 0}; !bytes.Equal(s[:12], want) {
		t.Fatal(s[:12])
	}
	if string(s[12:30]) != mitCookie || !bytes.Equal(s[32:48], xCookie) || len(s) != 48 {
		t.Fatal(s)
	}
	if len(xSetupRequest(nil)) != 12 {
		t.Fatal("no cookie")
	}
	want := []byte{73, 2, 5, 0, 0xe1, 1, 0, 0, 10, 0, 20, 0, 44, 1, 40, 0, 255, 255, 255, 255}
	if got := xGetImageRequest(0x1e1, 10, 20, 300, 40); !bytes.Equal(got, want) {
		t.Fatal(got)
	}
	// The refusals say why.
	for _, c := range []struct {
		b    []byte
		want string
	}{
		{append([]byte{0, 3, 11, 0, 0, 0, 1, 0}, "No!\x00"...), "No!"},
		{[]byte{2, 0, 11, 0, 0, 0, 0, 0}, "the X server asks for more authentication"},
		{[]byte{7, 0, 11, 0, 0, 0, 0, 0}, "the X server refused the connection"},
		{[]byte{1, 0, 11, 0, 0, 0, 0, 0}, errShortSetup.Error()},
	} {
		if _, err := ParseSetupReply(c.b); err == nil || err.Error() != c.want {
			t.Errorf("%v: %v", c.b, err)
		}
	}
}

func TestG202dPixels(t *testing.T) {
	// 565: pure red, pure green, pure blue, white.
	src := []byte{0xf8, 0x00, 0x07, 0xe0, 0x00, 0x1f, 0xff, 0xff}
	out := make([]byte, 16)
	f := ZPixmapFormat{BPP: 16, Pad: 32, BigEndian: true, RedMask: 0xf800, GreenMask: 0x7e0, BlueMask: 0x1f}
	if err := ZpixmapToRgba(src, 4, 1, f, out, 0); err != nil {
		t.Fatal(err)
	}
	if want := []byte{255, 0, 0, 255, 0, 255, 0, 255, 0, 0, 255, 255, 255, 255, 255, 255}; !bytes.Equal(out, want) {
		t.Fatal(out)
	}
	half := DownscaleRgba([]byte{0, 0, 0, 255, 200, 100, 50, 255, 100, 0, 0, 255, 100, 100, 100, 255}, 2, 2, 1, 1)
	if !bytes.Equal(half, []byte{100, 50, 38, 255}) {
		t.Fatal(half)
	}
	// 24 bpp, little-endian, padded rows.
	f24 := ZPixmapFormat{BPP: 24, Pad: 32, RedMask: 0xff0000, GreenMask: 0xff00, BlueMask: 0xff}
	out = make([]byte, 8)
	if err := ZpixmapToRgba([]byte{3, 2, 1, 0, 6, 5, 4, 0}, 1, 2, f24, out, 0); err == nil {
		// One pixel a row, each row padded to 4 bytes: rows at 0 and 4.
		if !bytes.Equal(out, []byte{1, 2, 3, 255, 4, 5, 6, 255}) {
			t.Fatal(out)
		}
	} else {
		t.Fatal(err)
	}
	if err := ZpixmapToRgba(make([]byte, 8), 8, 1, ZPixmapFormat{BPP: 8, Pad: 8}, make([]byte, 32), 0); err == nil || err.Error() != "can't read 8-bit pixels" {
		t.Fatal(err)
	}
	if err := ZpixmapToRgba(make([]byte, 3), 1, 1, f, make([]byte, 4), 0); err == nil {
		t.Fatal("short")
	}
}

func TestG202dGrabInStrips(t *testing.T) {
	f := &fakeX{width: 1200, height: 1000, cookie: xCookie}
	x := openFake(t, f)
	if x.Width() != 1200 || x.Height() != 1000 {
		t.Fatal(x.Width(), x.Height())
	}
	img, err := x.Grab(nil)
	if err != nil || img.Width != 1200 || img.Height != 1000 {
		t.Fatal(img.Width, img.Height, err)
	}
	// 4.8 MB of pixels: more than one GetImage, all ZPixmap, covering every row once.
	gets := f.images()
	rows := 0
	for _, g := range gets {
		if g.format != 2 || g.x != 0 || g.width != 1200 {
			t.Fatal(g)
		}
		rows += g.height
	}
	if len(gets) < 2 || rows != 1000 {
		t.Fatal(gets)
	}
	for _, p := range [][2]int{{0, 0}, {517, 873}, {1199, 999}} {
		o := (p[1]*1200 + p[0]) * 4
		want := xPixel(p[0], p[1])
		if !bytes.Equal(img.RGBA[o:o+4], []byte{want[0], want[1], want[2], 255}) {
			t.Fatal(p, img.RGBA[o:o+4])
		}
	}
	x.Close()
	if !x.Closed() {
		t.Fatal("open")
	}
}

func TestG202dShotOfAMonitor(t *testing.T) {
	f := &fakeX{width: 1000, height: 400, cookie: xCookie}
	x := openFake(t, f)
	shot, err := x.Shot(200, 0.9, &Rect{600, 100, 400, 300})
	if err != nil || shot.Width != 200 || shot.Height != 150 {
		t.Fatal(shot.Width, shot.Height, err)
	}
	if got := f.images(); !reflect.DeepEqual(got, []getImg{{600, 100, 400, 300, 2}}) {
		t.Fatal(got)
	}
	raw, _ := base64.StdEncoding.DecodeString(shot.Data)
	img, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil || img.Bounds().Dx() != 200 || img.Bounds().Dy() != 150 {
		t.Fatal(err)
	}
	// Blue is 0x80 everywhere in the fake's picture.
	_, _, b, _ := img.At(100, 75).RGBA()
	if d := int(b>>8) - 0x80; d < -12 || d > 12 {
		t.Fatal(b >> 8)
	}
	// Asked past the root: clamped to it.
	if _, err := x.Grab(&Rect{900, 0, 400, 400}); err != nil {
		t.Fatal(err)
	}
	if got := f.images(); got[len(got)-1] != (getImg{900, 0, 100, 400, 2}) {
		t.Fatal(got)
	}
}

func TestG202dDescribeAndXwayland(t *testing.T) {
	x := openFake(t, &fakeX{width: 1000, height: 400, cookie: xCookie})
	if x.Xwayland() {
		t.Fatal("xwayland")
	}
	if got := x.Describe(); got != "Fake 0, 1000x400, depth 24, 32 bpp LE, masks ff0000/ff00/ff" {
		t.Fatal(got)
	}
	y := openFake(t, &fakeX{width: 1000, height: 400, cookie: xCookie, xwayland: true})
	if !y.Xwayland() || !strings.Contains(y.Describe(), "(Xwayland)") {
		t.Fatal(y.Describe())
	}
}

// What @shenggxhz's phone showed (X: @shenggxhz): a root that reads back
// black. The grab says so, so it is never sent as the screen.
func TestG202dBlackGrab(t *testing.T) {
	lit := openFake(t, &fakeX{width: 400, height: 300, cookie: xCookie})
	if s, err := lit.Shot(200, 0.6, nil); err != nil || s.Black {
		t.Fatal(s.Black, err)
	}
	dark := openFake(t, &fakeX{width: 400, height: 300, cookie: xCookie, black: true})
	s, err := dark.Shot(200, 0.6, nil)
	if err != nil || !s.Black || s.Width != 200 || s.Height != 150 {
		t.Fatal(s.Black, s.Width, s.Height, err)
	}
	// One lit pixel (a dark desktop's text) is not black.
	rgba := make([]byte, 64*4)
	if !RgbaIsBlack(rgba) {
		t.Fatal("black")
	}
	rgba[37*4+1] = 90
	if RgbaIsBlack(rgba) {
		t.Fatal("lit")
	}
}

func TestG202dMonitors(t *testing.T) {
	f := &fakeX{width: 1000, height: 400, cookie: xCookie, randr: true, monitors: []fakeMon{
		{name: "DP-1", width: 600, height: 400},
		{name: "HDMI-2", x: 600, width: 400, height: 300, primary: true},
	}}
	got, err := openFake(t, f).Monitors()
	want := []XMonitor{{Name: "DP-1", Width: 600, Height: 400}, {Name: "HDMI-2", X: 600, Width: 400, Height: 300, Primary: true}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, err)
	}
	none, err := openFake(t, &fakeX{width: 1000, height: 400, cookie: xCookie}).Monitors()
	if err != nil || len(none) != 0 {
		t.Fatal(none, err)
	}
}

func TestG202dFollowsResize(t *testing.T) {
	// A monitor unplugged or the resolution lowered: the setup's size is
	// stale, and a grab of it would be BadMatch on every frame.
	f := &fakeX{width: 1000, height: 400, cookie: xCookie}
	x := openFake(t, f)
	f.resize(800, 300)
	img, err := x.Grab(nil)
	if err != nil || img.Width != 800 || img.Height != 300 || x.Width() != 800 || x.Height() != 300 {
		t.Fatal(img.Width, img.Height, err)
	}
	for _, g := range f.images() {
		if g.x+g.width > 800 || g.y+g.height > 300 {
			t.Fatal(g)
		}
	}
	shot, err := x.Shot(400, 0.8, &Rect{600, 0, 400, 400})
	if err != nil || shot.Width != 200 || shot.Height != 300 {
		t.Fatal(shot.Width, shot.Height, err)
	}
	// …and it grows again.
	f.resize(1200, 500)
	if img, err := x.Grab(nil); err != nil || img.Width != 1200 || x.Height() != 500 {
		t.Fatal(img.Width, x.Height(), err)
	}
}

func TestG202dSilentServer(t *testing.T) {
	f := &fakeX{width: 100, height: 100, cookie: xCookie, silent: true}
	o := f.opts(t)
	o.ReplyTimeout = 50 * time.Millisecond
	if _, err := OpenX11Grabber(o); err == nil || err.Error() != "the X server did not answer the connection in time" {
		t.Fatal(err)
	}
}

func TestG202dRefusedAndClosed(t *testing.T) {
	bad := &fakeX{width: 100, height: 100, cookie: bytes.Repeat([]byte{9}, 16)}
	if _, err := OpenX11Grabber(bad.opts(t)); err == nil || err.Error() != "Authorization required, but no authorization protocol specified" {
		t.Fatal(err)
	}
	x := openFake(t, &fakeX{width: 100, height: 100, cookie: xCookie})
	// An X error names itself and the request; the connection stays.
	if _, err := x.request([]byte{99, 0, 1, 0}); err == nil || err.Error() != "X error 1 (request 99)" {
		t.Fatal(err)
	}
	if x.Closed() {
		t.Fatal("closed by an error")
	}
	x.Close()
	if _, err := x.Grab(nil); err == nil || !strings.Contains(err.Error(), "closed") {
		t.Fatal(err)
	}
	// No display at all.
	if _, err := OpenX11Grabber(X11Options{Getenv: func(string) string { return "" }}); err == nil || err.Error() != `can't read the display name ""` {
		t.Fatal(err)
	}
}

func TestG202dCookieFile(t *testing.T) {
	// $XAUTHORITY, then ~/.Xauthority (a temp HOME), then none.
	home := t.TempDir()
	d := XDisplayName{Display: 7}
	os.WriteFile(filepath.Join(home, ".Xauthority"), xauthEntry(65535, "", "", mitCookie, xCookie), 0o600)
	o := X11Options{Getenv: func(string) string { return "" }, Home: home, Hostname: "box"}
	if got := readXCookie(d, o); !bytes.Equal(got, xCookie) {
		t.Fatal(got)
	}
	other := filepath.Join(t.TempDir(), "auth")
	os.WriteFile(other, xauthEntry(256, "box", "7", mitCookie, bytes.Repeat([]byte{5}, 16)), 0o600)
	o.Getenv = func(k string) string {
		if k == "XAUTHORITY" {
			return other
		}
		return ""
	}
	if got := readXCookie(d, o); !bytes.Equal(got, bytes.Repeat([]byte{5}, 16)) {
		t.Fatal(got)
	}
	o.Getenv = func(string) string { return filepath.Join(home, "missing") }
	if got := readXCookie(d, o); got != nil {
		t.Fatal(got)
	}
}
