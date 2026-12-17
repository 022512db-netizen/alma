package linuxscreen

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/screenlive"
)

// fakePtr is a virtual pointer that only writes down what it was told.
type fakePtr struct {
	mu     sync.Mutex
	events []string
	closed bool
}

func (p *fakePtr) note(f string, a ...any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.events = append(p.events, fmt.Sprintf(f, a...))
}
func (p *fakePtr) Move(x, y, w, h float64)          { p.note("move %g,%g in %gx%g", x, y, w, h) }
func (p *fakePtr) Button(code uint32, pressed bool) { p.note("button %d %v", code, pressed) }
func (p *fakePtr) Scroll(dx, dy float64)            { p.note("scroll %g,%g", dx, dy) }
func (p *fakePtr) Close()                           { p.mu.Lock(); p.closed = true; p.mu.Unlock() }
func (p *fakePtr) Closed() bool                     { p.mu.Lock(); defer p.mu.Unlock(); return p.closed }
func (p *fakePtr) seen() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := p.events
	p.events = nil
	return out
}

// wlRig is a Hyprland session as the screen sees it: hyprctl, grim and
// wtype answered here, nothing run.
type wlRig struct {
	mu       sync.Mutex
	env      map[string]string
	asleep   bool
	grimFail int
	ran      []string
	pic      []byte
	now      time.Time
	slept    []time.Duration
	ptrs     []*fakePtr
	out      map[string]string
}

const wlMonitors = `[{"name":"Virtual-1","width":1600,"height":900,"x":0,"y":0,"scale":1,"transform":0,"focused":false,"dpmsStatus":true},
 {"name":"HDMI-A-1","description":"LG","width":1920,"height":1080,"x":1600,"y":0,"scale":1.5,"transform":0,"focused":true,"dpmsStatus":%v}]`

func (r *wlRig) run(tool string, args []string, _ time.Duration) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	line := tool + " " + strings.Join(args, " ")
	r.ran = append(r.ran, line)
	if v, ok := r.out[line]; ok {
		return []byte(v), nil
	}
	switch {
	case line == "hyprctl -j monitors":
		return []byte(fmt.Sprintf(wlMonitors, !r.asleep)), nil
	case line == "hyprctl cursorpos":
		return []byte("100, 200"), nil
	case tool == "hyprctl":
		r.asleep = false
		return []byte("ok"), nil
	case tool == "grim":
		if r.grimFail > 0 {
			r.grimFail--
			return nil, errors.New("grim gave no picture within 3s")
		}
		return r.pic, nil
	}
	return nil, nil
}

func (r *wlRig) count(line string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, l := range r.ran {
		if l == line {
			n++
		}
	}
	return n
}

func (r *wlRig) last(prefix string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for _, l := range r.ran {
		if strings.HasPrefix(l, prefix) {
			out = append(out, l)
		}
	}
	return out
}

func newWlRig(t *testing.T) (*wlRig, *screenlive.OwnScreen) {
	raw, err := base64.StdEncoding.DecodeString(grey(t, 64, 36, 200))
	if err != nil {
		t.Fatal(err)
	}
	r := &wlRig{env: map[string]string{"HYPRLAND_INSTANCE_SIGNATURE": "abc", "WAYLAND_DISPLAY": "wayland-1"}, pic: raw, now: time.Unix(5000, 0)}
	first := &fakePtr{}
	r.ptrs = append(r.ptrs, first)
	s := WaylandScreen(WaylandScreenOptions{
		Pointer: first,
		Connect: func() (PointerDevice, error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			p := &fakePtr{}
			r.ptrs = append(r.ptrs, p)
			return p, nil
		},
		// GTK3 says 1 for the 1.5-scaled monitor.
		System: func() ([]SystemDisplay, int64) {
			return []SystemDisplay{
				{ID: 11, Label: "Virtual-1", Bounds: Rect{Width: 1600, Height: 900}, Scale: 1},
				{ID: 12, Label: "HDMI-A-1", Bounds: Rect{X: 1600, Width: 1280, Height: 720}, Scale: 1},
			}, 11
		},
		Tools: &Tools{Getenv: func(k string) string { r.mu.Lock(); defer r.mu.Unlock(); return r.env[k] }, Run: r.run},
		Now:   func() time.Time { r.mu.Lock(); defer r.mu.Unlock(); return r.now },
		Sleep: func(d time.Duration) { r.mu.Lock(); r.slept = append(r.slept, d); r.mu.Unlock() },
		Logf:  func(string, ...any) {},
	})
	t.Cleanup(s.Close)
	return r, s
}

func TestG202hWaylandShots(t *testing.T) {
	r, s := newWlRig(t)
	ctx := context.Background()
	twelve := int64(12)
	f, err := s.Shot(ctx, screenlive.OwnShot{DisplayID: &twelve, MaxWidth: 4000, Quality: 0.6})
	if err != nil || f.Width != 64 || f.Height != 36 || f.Data != base64.StdEncoding.EncodeToString(r.pic) {
		t.Fatalf("%+v %v", f, err)
	}
	// The output by name at its real fractional scale.
	if got := r.last("grim"); !reflect.DeepEqual(got, []string{"grim -t jpeg -q 60 -s 1.5000 -o HDMI-A-1 -"}) {
		t.Fatal(got)
	}
	// Asked for again at once: the outputs are known for 2s.
	if _, err := s.Shot(ctx, screenlive.OwnShot{DisplayID: &twelve, MaxWidth: 640, Quality: 0.5}); err != nil {
		t.Fatal(err)
	}
	if n := r.count("hyprctl -j monitors"); n != 2 {
		t.Fatal(n)
	}
	if got := r.last("grim")[1]; got != "grim -t jpeg -q 50 -s 0.500 -o HDMI-A-1 -" {
		t.Fatal(got)
	}
	// Without sharp capture: the region; and the primary unless asked.
	r.env["ALMA_NO_LINUX_SHARP_CAPTURE"] = "1"
	if _, err := s.Shot(ctx, screenlive.OwnShot{MaxWidth: 800, Quality: 0.5}); err != nil {
		t.Fatal(err)
	}
	if got := r.last("grim")[2]; got != "grim -t jpeg -q 50 -s 0.500 -g 0,0 1600x900 -" {
		t.Fatal(got)
	}
	// A picture of no known size: the size it was asked at.
	r.pic = []byte("not a jpeg")
	f, err = s.Shot(ctx, screenlive.OwnShot{MaxWidth: 800, Quality: 0.5})
	if err != nil || f.Width != 800 || f.Height != 450 {
		t.Fatalf("%+v %v", f, err)
	}

	ds, err := s.Displays(ctx)
	if err != nil || len(ds) != 2 || ds[1].Name != "HDMI-A-1 · LG" || ds[1].Scale != 1.5 || !ds[1].Primary || ds[0].Primary {
		t.Fatalf("%+v %v", ds, err)
	}
	if !s.HonorsCursor {
		t.Fatal("cursor")
	}
}

func TestG202hWaylandWakes(t *testing.T) {
	r, s := newWlRig(t)
	ctx := context.Background()
	twelve := int64(12)
	r.asleep = true
	if _, err := s.Shot(ctx, screenlive.OwnShot{DisplayID: &twelve, MaxWidth: 640, Quality: 0.5}); err != nil {
		t.Fatal(err)
	}
	if got := r.last("hyprctl dispatch"); !reflect.DeepEqual(got, []string{"hyprctl dispatch dpms on HDMI-A-1"}) {
		t.Fatal(got)
	}
	// The idle daemon is told: a one-pixel jiggle back to the cursor, in the whole layout.
	if got := r.ptrs[0].seen(); !reflect.DeepEqual(got, []string{"move 99,200 in 2880x900", "move 100,200 in 2880x900"}) {
		t.Fatal(got)
	}

	// grim fails with the monitors awake: the failure is the answer.
	r.now = r.now.Add(time.Minute)
	r.grimFail = 1
	if _, err := s.Shot(ctx, screenlive.OwnShot{DisplayID: &twelve, MaxWidth: 640, Quality: 0.5}); err == nil || !strings.Contains(err.Error(), "no picture") {
		t.Fatal(err)
	}
	// grim fails because they went to sleep in between: woken, then once more.
	// The shot's own check is still fresh (2s), so only the retry looks.
	r.grimFail = 1
	r.asleep = true
	before := len(r.last("grim"))
	r.now = r.now.Add(time.Second)
	if _, err := s.Shot(ctx, screenlive.OwnShot{DisplayID: &twelve, MaxWidth: 640, Quality: 0.5}); err != nil {
		t.Fatal(err)
	}
	if got := len(r.last("grim")) - before; got != 2 {
		t.Fatal(got)
	}
	if len(r.last("hyprctl dispatch")) != 2 {
		t.Fatal(r.last("hyprctl dispatch"))
	}
}

func TestG202hWaylandInput(t *testing.T) {
	r, s := newWlRig(t)
	ctx := context.Background()
	in := func(kv ...any) error {
		o := jsonx.NewObject()
		for i := 0; i+1 < len(kv); i += 2 {
			o.Set(kv[i].(string), kv[i+1])
		}
		return s.Input(ctx, o)
	}
	p := r.ptrs[0]
	if err := in("kind", "pointer", "action", "click", "x", 0.5, "y", 0.5, "display_id", 12.0); err != nil {
		t.Fatal(err)
	}
	if got := p.seen(); !reflect.DeepEqual(got, []string{"move 2240,360 in 2880x900", "button 272 true", "button 272 false"}) {
		t.Fatal(got)
	}
	if !reflect.DeepEqual(r.slept, []time.Duration{ClickStep, ClickStep}) {
		t.Fatal(r.slept)
	}
	if err := in("kind", "scroll", "x", 0.0, "y", 0.0, "dx", 3.0, "dy", -40.0); err != nil {
		t.Fatal(err)
	}
	if got := p.seen(); !reflect.DeepEqual(got, []string{"move 0,0 in 2880x900", "scroll -3,40"}) {
		t.Fatal(got)
	}
	if err := in("kind", "key", "key", "cmd+c"); err != nil {
		t.Fatal(err)
	}
	if err := in("kind", "key", "key", "ctrl+bogus"); err == nil || err.Error() != "Unknown key: ctrl+bogus" {
		t.Fatal(err)
	}
	if err := in("kind", "text", "text", "hi\n\nthere"); err != nil {
		t.Fatal(err)
	}
	want := []string{"wtype -M ctrl -k c -m ctrl", "wtype -- hi", "wtype -k Return", "wtype -k Return", "wtype -- there"}
	if got := r.last("wtype"); !reflect.DeepEqual(got, want) {
		t.Fatal(got)
	}

	// The compositor hung up: the next move connects again.
	p.Close()
	if err := in("kind", "pointer", "action", "move", "x", 0.0, "y", 0.0); err != nil {
		t.Fatal(err)
	}
	if len(r.ptrs) != 2 || len(r.ptrs[1].seen()) != 1 {
		t.Fatal(len(r.ptrs))
	}
	s.Close()
	if !r.ptrs[1].Closed() {
		t.Fatal("not closed")
	}
}

// G202l: the shown monitor's workspaces, and switching them.
func TestG202lWaylandWorkspaces(t *testing.T) {
	r, s := newWlRig(t)
	ctx := context.Background()
	r.out = map[string]string{
		"hyprctl -j workspaces": `[{"id":1,"name":"1","monitor":"Virtual-1","windows":1},{"id":2,"name":"2","monitor":"HDMI-A-1","windows":0}]`,
		"hyprctl -j clients":    `[{"class":"kitty","workspace":{"id":1},"focusHistoryID":0,"mapped":true}]`,
	}
	eleven := int64(11)
	got, err := s.Workspaces(ctx, &eleven)
	if err != nil || len(got) != 1 || got[0].Val("id") != "1" || jsonx.MarshalString(got[0].Val("apps")) != `["kitty"]` {
		t.Fatalf("%v %v", got, err)
	}
	// No display given: the focused monitor's.
	if got, err = s.Workspaces(ctx, nil); err != nil || len(got) != 1 || got[0].Val("id") != "2" {
		t.Fatalf("%v %v", got, err)
	}
	// The compositor can't say: none to tell.
	r.out["hyprctl -j workspaces"] = "not json"
	if got, err = s.Workspaces(ctx, nil); err != nil || got != nil {
		t.Fatalf("%v %v", got, err)
	}
	if err := s.SwitchWorkspace(ctx, "2"); err != nil {
		t.Fatal(err)
	}
	if got := r.last("hyprctl dispatch workspace"); !reflect.DeepEqual(got, []string{"hyprctl dispatch workspace 2"}) {
		t.Fatal(got)
	}
}

func TestG202lWaylandLocked(t *testing.T) {
	r := &wlRig{env: map[string]string{"HYPRLAND_INSTANCE_SIGNATURE": "sig"}, pic: []byte{0xff, 0xd8}, now: time.Unix(100, 0)}
	locked := true
	s := WaylandScreen(WaylandScreenOptions{
		Pointer: &fakePtr{},
		System: func() ([]SystemDisplay, int64) {
			return []SystemDisplay{{ID: 1, Bounds: Rect{Width: 100, Height: 100}, Scale: 1}}, 1
		},
		Tools:    &Tools{Getenv: func(k string) string { return r.env[k] }, Run: r.run},
		IsLocked: func() bool { return locked },
		Now:      func() time.Time { return r.now },
	})
	_, err := s.Shot(context.Background(), screenlive.OwnShot{MaxWidth: 100, Quality: 0.8})
	if err == nil {
		t.Fatal("expected locked error, got nil")
	}
	if ce := screenlive.CaptureErrorFor(err); ce.Code != "locked" {
		t.Fatalf("expected locked error, got %+v (%v)", ce, err)
	}
	if len(r.last("grim")) != 0 {
		t.Fatalf("grim should not run while locked: %v", r.ran)
	}
	locked = false
	f, err := s.Shot(context.Background(), screenlive.OwnShot{MaxWidth: 100, Quality: 0.8})
	if err != nil || f == nil {
		t.Fatalf("expected frame after unlock, got f=%v err=%v", f, err)
	}
}
