package linuxscreen

import (
	"encoding/binary"
	"errors"
	"net"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The compositor is an in-test fake on a net.Pipe; nothing dials a real
// Wayland socket.

type global struct {
	name    uint32
	iface   string
	version uint32
}

// fakeCompositor answers the registry with globals at the sync, or with
// what answer writes when set; every request it reads goes to got.
type fakeCompositor struct {
	globals []global
	answer  func(c net.Conn)
	silent  bool
	got     chan event
	server  net.Conn
}

func (f *fakeCompositor) dial(t *testing.T) func(string) (net.Conn, error) {
	return func(path string) (net.Conn, error) {
		if path != "/run/user/1000/wayland-1" {
			t.Errorf("dialled %q", path)
		}
		client, server := net.Pipe()
		f.server = server
		f.got = make(chan event, 64)
		go func() {
			defer close(f.got)
			for {
				e, err := readEvent(server)
				if err != nil {
					return
				}
				f.got <- e
				if e.object == wlDisplay && e.opcode == displaySync && !f.silent {
					if f.answer != nil {
						f.answer(server)
						continue
					}
					for _, g := range f.globals {
						server.Write(wireMessage(wlRegistry, 0, wu(g.name), ws(g.iface), wu(g.version)))
					}
					server.Write(wireMessage(wlCallback, 0, wu(77)))
				}
			}
		}()
		return client, nil
	}
}

// next is the next request, as "object.opcode u32 u32 …".
func (f *fakeCompositor) next(t *testing.T) string {
	t.Helper()
	select {
	case e, ok := <-f.got:
		if !ok {
			t.Fatal("hung up")
		}
		parts := []string{itoa(e.object) + "." + itoa(e.opcode)}
		for i := 0; i+4 <= len(e.body); i += 4 {
			parts = append(parts, itoa(binary.LittleEndian.Uint32(e.body[i:])))
		}
		return strings.Join(parts, " ")
	case <-time.After(2 * time.Second):
		t.Fatal("no request")
	}
	return ""
}

func itoa(v uint32) string { return strconv.FormatUint(uint64(v), 10) }

func uitoa(v uint32) string { return itoa(v) }

const sockPath = "/run/user/1000/wayland-1"

func TestG202bSocketPath(t *testing.T) {
	env := func(kv map[string]string) func(string) string { return func(k string) string { return kv[k] } }
	for _, c := range []struct {
		env  map[string]string
		want string
	}{
		{map[string]string{"WAYLAND_DISPLAY": "wayland-1", "XDG_RUNTIME_DIR": "/run/user/1000"}, sockPath},
		{map[string]string{"WAYLAND_DISPLAY": "/tmp/wl-0", "XDG_RUNTIME_DIR": "/run/user/1000"}, "/tmp/wl-0"},
		{map[string]string{"WAYLAND_DISPLAY": "wayland-1"}, ""},
		{map[string]string{"XDG_RUNTIME_DIR": "/run/user/1000"}, ""},
	} {
		if got := SocketPath(env(c.env)); got != c.want {
			t.Errorf("%v: %q", c.env, got)
		}
	}
	if _, err := (&Wayland{}).Globals(""); err == nil || err.Error() != "WAYLAND_DISPLAY is not set" {
		t.Fatal(err)
	}
}

func TestG202bWireMessage(t *testing.T) {
	// The bind: a 31-byte name plus its NUL is 32, no padding.
	m := wireMessage(wlRegistry, registryBind, wu(9), ws(pointerManager), wu(2), wu(managerID))
	if len(m) != 8+4+4+32+4+4 || binary.LittleEndian.Uint32(m[4:])>>16 != uint32(len(m)) {
		t.Fatal(len(m))
	}
	// "abc" + NUL pads to 4; "abcd" + NUL to 8.
	if got := len(wireMessage(1, 0, ws("abc"))); got != 16 {
		t.Fatal(got)
	}
	if got := len(wireMessage(1, 0, ws("abcd"))); got != 20 {
		t.Fatal(got)
	}
	// Fixed point: 24.8, rounded.
	m = wireMessage(5, pointerAxis, wf(-10.5))
	if int32(binary.LittleEndian.Uint32(m[8:])) != -2688 {
		t.Fatal(m)
	}
}

func TestG202bGlobals(t *testing.T) {
	f := &fakeCompositor{globals: []global{{1, "wl_compositor", 6}, {9, "zwlr_screencopy_manager_v1", 3}}}
	got, err := (&Wayland{Dial: f.dial(t)}).Globals(sockPath)
	if err != nil || !reflect.DeepEqual(got, map[string]bool{"wl_compositor": true, "zwlr_screencopy_manager_v1": true}) {
		t.Fatal(got, err)
	}
	if f.next(t) != "1.1 2" || f.next(t) != "1.0 3" {
		t.Fatal("hello")
	}

	silent := &fakeCompositor{silent: true}
	if _, err := (&Wayland{Dial: silent.dial(t), Timeout: 50 * time.Millisecond}).Globals(sockPath); err == nil || err.Error() != "The Wayland compositor did not answer" {
		t.Fatal(err)
	}
	gone := &fakeCompositor{answer: func(c net.Conn) { c.Close() }}
	if _, err := (&Wayland{Dial: gone.dial(t)}).Globals(sockPath); err == nil || err.Error() != "The Wayland connection closed" {
		t.Fatal(err)
	}
	refused := &Wayland{Dial: func(string) (net.Conn, error) { return nil, errors.New("connect ENOENT") }}
	if _, err := refused.Globals(sockPath); err == nil || err.Error() != "connect ENOENT" {
		t.Fatal(err)
	}
}

func TestG202bVirtualPointer(t *testing.T) {
	f := &fakeCompositor{globals: []global{{1, "wl_seat", 9}, {12, pointerManager, 3}}}
	w := &Wayland{Dial: f.dial(t), Now: func() time.Time { return time.UnixMilli(4242) }}
	p, err := w.ConnectPointer(sockPath)
	if err != nil {
		t.Fatal(err)
	}
	f.next(t)
	f.next(t)
	// Bound at version 2 at most, then the pointer made.
	if got := f.next(t); !strings.HasPrefix(got, "2.0 12 32 ") || !strings.HasSuffix(got, " 2 4") {
		t.Fatal(got)
	}
	if got := f.next(t); got != "4.0 0 5" {
		t.Fatal(got)
	}

	go func() {
		p.Move(1280.4, -5, 1920, 1080)
		p.Move(5000, 10, 0, 0)
		p.Button(BtnRight, true)
		p.Scroll(0, 30)
		p.Scroll(-10.5, 0)
	}()
	want := []string{
		"5.1 4242 1280 0 1920 1080", "5.4",
		"5.1 4242 0 0 1 1", "5.4",
		"5.2 4242 273 1", "5.4",
		"5.5 0", "5.3 4242 0 7680", "5.4",
		"5.5 0", "5.3 4242 1 " + uitoa(uint32(0xffffffff-2688+1)), "5.4",
	}
	for i, w := range want {
		if got := f.next(t); got != w {
			t.Fatalf("%d: %q, want %q", i, got, w)
		}
	}

	// The compositor hangs up: closed, and writes go nowhere.
	f.server.Close()
	deadline := time.Now().Add(2 * time.Second)
	for !p.Closed() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !p.Closed() {
		t.Fatal("not closed")
	}
	p.Button(BtnLeft, true)
	p.Close()

	// Version 1: no axis source.
	v1 := &fakeCompositor{globals: []global{{3, pointerManager, 1}}}
	p, err = (&Wayland{Dial: v1.dial(t), Now: func() time.Time { return time.UnixMilli(1) }}).ConnectPointer(sockPath)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	for range 4 {
		v1.next(t)
	}
	go p.Scroll(0, 1)
	if got := v1.next(t); got != "5.3 1 0 256" {
		t.Fatal(got)
	}
}

func TestG202bNoVirtualPointer(t *testing.T) {
	gnome := &fakeCompositor{globals: []global{{1, "wl_compositor", 6}}}
	if _, err := (&Wayland{Dial: gnome.dial(t)}).ConnectPointer(sockPath); !errors.Is(err, ErrNoVirtualPointer) {
		t.Fatal(err)
	}
	broken := &fakeCompositor{answer: func(c net.Conn) {
		c.Write(wireMessage(wlDisplay, 0, wu(2), wu(1), ws("invalid object 2")))
	}}
	if _, err := (&Wayland{Dial: broken.dial(t)}).ConnectPointer(sockPath); err == nil || err.Error() != "Wayland error: invalid object 2" {
		t.Fatal(err)
	}
	silent := &fakeCompositor{silent: true}
	if _, err := (&Wayland{Dial: silent.dial(t), Timeout: 50 * time.Millisecond}).ConnectPointer(sockPath); err == nil || err.Error() != "The Wayland compositor did not answer" {
		t.Fatal(err)
	}
}

// play is what the sink saw, in order: move, wait N, +code, -code.
func play(action string, button uint32) []string {
	var seen []string
	PlayPointer(action, button, PointerSink{
		Move: func() error { seen = append(seen, "move"); return nil },
		Button: func(code uint32, pressed bool) {
			s := "-"
			if pressed {
				s = "+"
			}
			seen = append(seen, s+uitoa(code))
		},
		Wait: func(d time.Duration) { seen = append(seen, "wait "+uitoa(uint32(d.Milliseconds()))) },
	})
	return seen
}

func TestG202bPlayPointer(t *testing.T) {
	step := "wait 20"
	l, r, m := uitoa(BtnLeft), uitoa(BtnRight), uitoa(BtnMiddle)
	for _, c := range []struct {
		action string
		button uint32
		want   []string
	}{
		{"click", BtnLeft, []string{"move", step, "+" + l, step, "-" + l}},
		{"click", BtnRight, []string{"move", step, "+" + r, step, "-" + r}},
		{"double", BtnRight, []string{"move", step, "+" + l, step, "-" + l, "wait 30", "+" + l, step, "-" + l}},
		{"right", BtnLeft, []string{"move", step, "+" + r, step, "-" + r}},
		{"middle", BtnLeft, []string{"move", step, "+" + m, step, "-" + m}},
		{"down", BtnLeft, []string{"move", step, "+" + l}},
		{"up", BtnLeft, []string{"move", step, "-" + l}},
		{"move", BtnLeft, []string{"move"}},
	} {
		if got := play(c.action, c.button); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v", c.action, got)
		}
	}
	// A move that fails stops the action.
	pressed := false
	err := PlayPointer("click", BtnLeft, PointerSink{
		Move:   func() error { return errors.New("gone") },
		Button: func(uint32, bool) { pressed = true },
		Wait:   func(time.Duration) {},
	})
	if err == nil || pressed {
		t.Fatal(err)
	}
	if ButtonCode("") != BtnLeft || ButtonCode("left") != BtnLeft || ButtonCode("right") != BtnRight || ButtonCode("middle") != BtnMiddle {
		t.Fatal("codes")
	}
}
