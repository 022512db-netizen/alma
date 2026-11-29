//go:build darwin

package herdr

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"
)

// TestSlVDHelperProcess is the helper, when TestSlVDHelperLive runs this
// binary as one.
func init() {
	// The helper's probe (slVDLook) in a test binary: TestSlVDProbeProcess.
	slVDProbeCmd = func() *exec.Cmd {
		c := exec.Command(os.Args[0], "-test.run=^TestSlVDProbeProcess$")
		c.Env = append(os.Environ(), "ALMA_VD_PROBE=1")
		return c
	}
}

func TestSlVDProbeProcess(t *testing.T) {
	if os.Getenv("ALMA_VD_PROBE") != "1" {
		t.Skip("run by slVDLook")
	}
	os.Exit(SlVDProbeMain(os.Stdout))
}

func TestSlVDHelperProcess(t *testing.T) {
	if os.Getenv("ALMA_VD_HELPER") != "1" {
		t.Skip("run by TestSlVDHelperLive")
	}
	args := []string{"393", "852", "0"}
	if a := os.Getenv("ALMA_VD_ARGS"); a != "" {
		args = strings.Fields(a)
	}
	os.Exit(SlVDHelperMain(args, os.Stdin, os.Stdout))
}

// TestSlVDHelperLive makes the real display on this Mac (ALMA_VD_LIVE=1;
// needs a Mac with a display, real or virtual, and awake), captures it,
// and checks the helper's going takes it away.
func TestSlVDHelperLive(t *testing.T) {
	if os.Getenv("ALMA_VD_LIVE") != "1" {
		t.Skip("ALMA_VD_LIVE=1 makes a real display")
	}
	if err := slLoadVD(); err != nil {
		t.Fatal(err)
	}
	own := slVD.mainID()
	cmd, in, sc, info := slVDLiveHelper(t, "393 852 0")
	t.Logf("display %+v", info)
	slVDLiveOwnStaysMain(t, own, info, 0)
	if info.Width != 786 || info.Height != 1704 || info.Scale != 2 {
		t.Errorf("size %v×%v", info.Width, info.Height)
	}
	if !SlVDOnline(info.ID) {
		t.Fatal("not online")
	}
	mb := slVD.bounds(own)
	if x, y := SlVDBeside(mb.X, mb.Y, 786, 1704, 0); info.X != float64(x) || info.Y != float64(y) {
		t.Errorf("at %v,%v; main %+v: not left of it (%d,%d)", info.X, info.Y, mb, x, y)
	}
	if m := slVD.curMode(info.ID); m == 0 || slVD.modePW(m) != 2*786 {
		t.Errorf("not drawn at 2×")
	} else {
		slVD.cfRelease(m)
	}
	srcs, err := SlListSources(true, false)
	if err != nil {
		t.Logf("sources: %v", err)
	}
	found := false
	for _, s := range srcs {
		if d, _, ok := SlParseSource(s.ID); ok && d == info.ID {
			found = true
		}
	}
	if !found {
		t.Errorf("not a capture source: %+v", srcs)
	} else {
		var frames atomic.Int32
		var fw, fh atomic.Int32
		cp, err := SlStartCapture(SlCaptureOptions{DisplayID: info.ID, MaxW: 4096, MaxH: 4096, FPS: 30, Video: func(f Z4NativeFrame) {
			frames.Add(1)
		}})
		if err != nil {
			t.Errorf("capture: %v", err)
		} else {
			time.Sleep(1500 * time.Millisecond)
			w, h := cp.Size()
			fw.Store(int32(w))
			fh.Store(int32(h))
			cp.Stop()
			t.Logf("captured %d frames at %d×%d", frames.Load(), w, h)
			if w*1704 != h*786 {
				t.Errorf("capture %d×%d is not the display's shape", w, h)
			}
		}
	}
	ask := func(w, h float64) (SlVirtualDisplayInfo, string) {
		fmt.Fprintf(in, "{\"w\":%g,\"h\":%g}\n", w, h)
		if !sc.Scan() {
			t.Fatal("no answer")
		}
		var re slVDLiveLine
		if err := json.Unmarshal(sc.Bytes(), &re); err != nil {
			t.Fatal(err)
		}
		return re.SlVirtualDisplayInfo, re.Error
	}
	if re, e := ask(393, 852); e != "" || re.ID != info.ID {
		t.Errorf("same shape again: %+v %q", re, e)
	}
	// The phone turned: a shape it has no mode for; a display in the other
	// slot takes over, above the first, both there for a moment.
	if _, e := ask(852, 393); e != ErrSlVDShape.Error() {
		t.Errorf("turn answered %q, want ErrSlVDShape; modes %s", e, slVDModeList(info.ID))
	}
	cmd2, in2, sc2, info2 := slVDLiveHelper(t, "852 393 1")
	ww, wh := SlVDSize(852, 393)
	mb = slVD.bounds(slVD.mainID())
	t.Logf("took over: %+v", info2)
	if x, y := SlVDBeside(mb.X, mb.Y, ww, wh, 1); info2.Width != float64(ww) || info2.Height != float64(wh) || info2.X != float64(x) || info2.Y != float64(y) {
		t.Errorf("second display %+v, want %d×%d at %d,%d (above the first)", info2, ww, wh, x, y)
	}
	// Drawn at 2× (seen from a fresh process: slVDLiveFreshMode).
	if w, pw := slVDLiveFreshMode(t, info2.ID); w != ww || pw != 2*ww {
		t.Errorf("second display's mode %d points / %d pixels wide, want %d / %d", w, pw, ww, 2*ww)
	}
	if b, ok := slVDLiveSeen(info.ID); !ok || b.X != mb.X-b.W || b.Y != mb.Y {
		t.Errorf("the first moved to %+v with the second there", b)
	}
	SlVDHandOver(info.ID, info2.ID)
	defer func() {
		in2.Close()
		_ = cmd2.Wait()
	}()
	start := time.Now()
	in.Close()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		t.Logf("helper exited after %v (%v)", time.Since(start), err)
	case <-time.After(8 * time.Second):
		cmd.Process.Kill()
		t.Fatal("helper did not exit")
	}
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end) && SlVDOnline(info.ID); {
		time.Sleep(50 * time.Millisecond)
	}
	if SlVDOnline(info.ID) {
		t.Fatalf("display %d still there %v after close", info.ID, time.Since(start))
	}
	t.Logf("gone %v after close", time.Since(start))
	// The first gone, the one that took over is asked again (slVDMgr does):
	// still 2×, still in its place.
	fmt.Fprintf(in2, "{\"w\":852,\"h\":393}\n")
	if !sc2.Scan() {
		t.Fatal("no answer from the second")
	}
	var again slVDLiveLine
	if err := json.Unmarshal(sc2.Bytes(), &again); err != nil || again.Error != "" {
		t.Errorf("second, asked again: %s (%v)", sc2.Bytes(), err)
	}
	t.Logf("second, asked again: %+v", again.SlVirtualDisplayInfo)
	if w, pw := slVDLiveFreshMode(t, info2.ID); w != ww || pw != 2*ww {
		t.Errorf("second display's mode once alone %d / %d wide, want %d / %d", w, pw, ww, 2*ww)
	}
}

type slVDLiveLine struct {
	SlVirtualDisplayInfo
	Error string `json:"error"`
}

// slVDLiveHelper runs a helper (args: phone width, height, slot) and reads
// where its display is.
func slVDLiveHelper(t *testing.T, args string) (*exec.Cmd, io.WriteCloser, *bufio.Scanner, SlVirtualDisplayInfo) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestSlVDHelperProcess$")
	cmd.Env = append(os.Environ(), "ALMA_VD_HELPER=1", "ALMA_VD_ARGS="+args)
	cmd.Stderr = os.Stderr
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(out)
	if !sc.Scan() {
		t.Fatal("no answer")
	}
	var info slVDLiveLine
	if err := json.Unmarshal(sc.Bytes(), &info); err != nil || info.Error != "" {
		t.Fatalf("helper: %s (%v)", sc.Bytes(), err)
	}
	return cmd, in, sc, info.SlVirtualDisplayInfo
}

// slVDModeList is display id's modes (points/pixels wide, and high), the
// duplicates (2×) too.
func slVDModeList(id uint32) string {
	var out []string
	slPool(func() {
		sel := objc.RegisterName
		opts := objc.ID(objc.GetClass("NSDictionary")).Send(sel("dictionaryWithObject:forKey:"), slVD.cfTrue, slVD.dupModes)
		arr := slVD.allModes(id, uintptr(opts))
		if arr == 0 {
			return
		}
		defer slVD.cfRelease(arr)
		for i := 0; i < slVD.arrCount(arr); i++ {
			m := slVD.arrAt(arr, i)
			out = append(out, fmt.Sprintf("%dx%d/%d", slVD.modeW(m), slVD.modeH(m), slVD.modePW(m)))
		}
	})
	return strings.Join(out, " ")
}

// slVDLiveCapture captures display id for a moment and answers its size.
func slVDLiveCapture(t *testing.T, id uint32) (int, int) {
	t.Helper()
	var frames atomic.Int32
	cp, err := SlStartCapture(SlCaptureOptions{DisplayID: id, MaxW: 4096, MaxH: 4096, FPS: 30, Video: func(Z4NativeFrame) { frames.Add(1) }})
	if err != nil {
		if strings.Contains(err.Error(), "-3801") {
			// No Screen Recording grant for this shell (an ssh session):
			// the display is checked, its capture is not.
			t.Logf("capture %d: no Screen Recording grant here: %v", id, err)
			return 0, 0
		}
		t.Errorf("capture %d: %v", id, err)
		return 0, 0
	}
	time.Sleep(1500 * time.Millisecond)
	w, h := cp.Size()
	cp.Stop()
	t.Logf("display %d: %d frames at %d×%d", id, frames.Load(), w, h)
	return w, h
}

// TestSlVDLiveOne makes one display (ALMA_VD_ONE="<w> <h> <slot>") and
// captures it.
func TestSlVDLiveOne(t *testing.T) {
	args := os.Getenv("ALMA_VD_ONE")
	if args == "" {
		t.Skip(`ALMA_VD_ONE="<w> <h> <slot>" makes a real display`)
	}
	if err := slLoadVD(); err != nil {
		t.Fatal(err)
	}
	own := slVD.mainID()
	cmd, in, _, info := slVDLiveHelper(t, args)
	defer func() { in.Close(); _ = cmd.Wait() }()
	t.Logf("display %+v", info)
	var slot int
	fmt.Sscan(strings.Fields(args)[2], &slot)
	slVDLiveOwnStaysMain(t, own, info, slot)
	slVDLiveCapture(t, info.ID)
}

// slVDLiveOwnStaysMain checks, from new processes (slVDLook), that the
// Mac's own display stays the main one, at the origin, with the phone's
// beside it (SlVDBeside): macOS moves a new display to main a second or two after it
// came (keepPlaced puts it back).
func slVDLiveOwnStaysMain(t *testing.T, own uint32, d SlVirtualDisplayInfo, slot int) {
	t.Helper()
	vd := &slVDisplay{id: d.ID, own: own, w: int(d.Width), h: int(d.Height), slot: slot}
	var seen slVDSeen
	bad := 0
	for end := time.Now().Add(6 * time.Second); time.Now().Before(end); time.Sleep(300 * time.Millisecond) {
		var ok bool
		if seen, ok = slVDLook(); ok && !vd.placedIn(seen) {
			bad++
		}
	}
	t.Logf("arrangement %+v; %d looks not in place", seen, bad)
	if !vd.placedIn(seen) {
		t.Errorf("after 6 s: %+v, want the Mac's own %d main at 0,0 and %d beside it", seen, own, d.ID)
	}
}

// TestSlVDLiveModeProc prints ALMA_VD_MODE's display's mode, from a
// process that first looks after the display came (slVDLiveFreshMode).
func TestSlVDLiveModeProc(t *testing.T) {
	var id uint32
	if _, err := fmt.Sscan(os.Getenv("ALMA_VD_MODE"), &id); err != nil {
		t.Skip("run by slVDLiveFreshMode")
	}
	if err := slLoadVD(); err != nil {
		t.Fatal(err)
	}
	m := slVD.curMode(id)
	if m == 0 {
		fmt.Println("MODE 0 0")
		return
	}
	defer slVD.cfRelease(m)
	fmt.Printf("MODE %d %d\n", slVD.modeW(m), slVD.modePW(m))
}

// slVDLiveFreshMode is display id's mode (points and pixels wide) as a
// process with an up-to-date view sees it: this one has no run loop, so
// its CoreGraphics (and ScreenCaptureKit's scale with it) knows nothing of
// a display that came after its first look.
func slVDLiveFreshMode(t *testing.T, id uint32) (int, int) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestSlVDLiveModeProc$", "-test.v")
	cmd.Env = append(os.Environ(), fmt.Sprintf("ALMA_VD_MODE=%d", id))
	out, _ := cmd.CombinedOutput()
	var w, pw int
	for _, l := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(l, "MODE ") {
			fmt.Sscan(strings.TrimPrefix(l, "MODE "), &w, &pw)
		}
	}
	return w, pw
}

// slVDLiveSeen is display id's bounds as a new process sees them.
func slVDLiveSeen(id uint32) (slCGRect, bool) {
	seen, ok := slVDLook()
	if !ok {
		return slCGRect{}, false
	}
	d, ok := seen.at(id)
	return slCGRect{X: d.X, Y: d.Y, W: d.W, H: d.H}, ok
}

// TestSlVDLiveBesideAnotherAppsDisplay: with another app's virtual display
// on the Mac (ALMA_VD_FOREIGN=1: a stand-in of UU Remote's, its only and
// main display, as on a MacBook with the lid closed) the phone's display
// is made beside it, five times over, and every display that was there
// stays exactly as it was (id, origin, size, which one is main): while
// ours is there, and once it has gone. ALMA_VD_SNAP=<dir> keeps each look
// as JSON (before.json, during-N.json, after-N.json).
func TestSlVDLiveBesideAnotherAppsDisplay(t *testing.T) {
	if os.Getenv("ALMA_VD_FOREIGN") != "1" {
		t.Skip("ALMA_VD_FOREIGN=1: another app's virtual display is on this Mac")
	}
	if err := slLoadVD(); err != nil {
		t.Fatal(err)
	}
	snap := func(name string, seen slVDSeen) {
		if dir := os.Getenv("ALMA_VD_SNAP"); dir != "" {
			b, _ := json.MarshalIndent(seen, "", "  ")
			_ = os.WriteFile(dir+"/"+name+".json", append(b, '\n'), 0o644)
		}
	}
	before, ok := slVDLook()
	if !ok {
		t.Fatal("no look at the displays")
	}
	snap("before", before)
	t.Logf("before: %+v", before)
	// unchanged: every display of before is in seen as it was, the main one
	// too; extra is the one display seen may have besides them.
	unchanged := func(when string, seen slVDSeen, extra uint32) {
		t.Helper()
		if seen.Main != before.Main {
			t.Errorf("%s: main %d, was %d", when, seen.Main, before.Main)
		}
		for _, b := range before.Displays {
			if s, ok := seen.at(b.ID); !ok || s != b {
				t.Errorf("%s: display %d is %+v (there: %v), was %+v", when, b.ID, s, ok, b)
			}
		}
		want := len(before.Displays)
		if extra != 0 {
			want++
			if _, ok := seen.at(extra); !ok {
				t.Errorf("%s: ours (%d) not there", when, extra)
			}
		}
		if len(seen.Displays) != want {
			t.Errorf("%s: %d displays, want %d: %+v", when, len(seen.Displays), want, seen)
		}
	}
	for round := 1; round <= 5; round++ {
		cmd, in, _, info := slVDLiveHelper(t, "393 852 0")
		t.Logf("round %d: ours %+v", round, info)
		if x, y := SlVDBeside(0, 0, int(info.Width), int(info.Height), 0); info.X != float64(x) || info.Y != float64(y) {
			t.Errorf("round %d: ours at %v,%v, want %d,%d (left of the main one)", round, info.X, info.Y, x, y)
		}
		// Watched for 4 s: macOS moves things a second or two after.
		var seen slVDSeen
		for end := time.Now().Add(4 * time.Second); time.Now().Before(end); time.Sleep(400 * time.Millisecond) {
			if s, ok := slVDLook(); ok {
				seen = s
				unchanged(fmt.Sprintf("round %d, on", round), s, info.ID)
			}
		}
		snap(fmt.Sprintf("during-%d", round), seen)
		in.Close()
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		select {
		case <-done:
		case <-time.After(8 * time.Second):
			cmd.Process.Kill()
			t.Fatalf("round %d: helper did not exit", round)
		}
		for end := time.Now().Add(4 * time.Second); time.Now().Before(end) && SlVDOnline(info.ID); {
			time.Sleep(50 * time.Millisecond)
		}
		after, _ := slVDLook()
		snap(fmt.Sprintf("after-%d", round), after)
		unchanged(fmt.Sprintf("round %d, off", round), after, 0)
	}
}

// TestSlVDLiveAlone: on a Mac with no display of its own (WindowServer's
// placeholder only, as a MacBook with its lid closed and no remote-desktop
// app connected: HQ, 2026-11-30), the phone's display is made, becomes the
// desktop at the phone's shape, takes over at a new shape, and when it
// goes the placeholder comes back. ALMA_VD_ALONE="<w> <h>" is the phone's
// canvas (points).
func TestSlVDLiveAlone(t *testing.T) {
	args := os.Getenv("ALMA_VD_ALONE")
	if args == "" {
		t.Skip(`ALMA_VD_ALONE="<w> <h>" makes a real display on a Mac with none of its own`)
	}
	if err := slLoadVD(); err != nil {
		t.Fatal(err)
	}
	if !slVDHeadless() {
		t.Skip("this Mac has a display of its own")
	}
	var pw, ph float64
	fmt.Sscan(args, &pw, &ph)
	placeholder := slVD.mainID()
	pb := slVD.bounds(placeholder)
	t.Logf("before: placeholder %d %.0f×%.0f, online %v", placeholder, pb.W, pb.H, slOnline())
	check := func(name string, info SlVirtualDisplayInfo, w, h int) {
		t.Helper()
		if info.Width != float64(w) || info.Height != float64(h) || info.Scale != 2 {
			t.Errorf("%s: %+v, want %d×%d at 2×", name, info, w, h)
		}
		if fw, fpw := slVDLiveFreshMode(t, info.ID); fw != w || fpw != 2*w {
			t.Errorf("%s: mode %d points / %d pixels wide, want %d / %d", name, fw, fpw, w, 2*w)
		}
		var seen slVDSeen
		for end := time.Now().Add(4 * time.Second); time.Now().Before(end); time.Sleep(300 * time.Millisecond) {
			if s, ok := slVDLook(); ok {
				seen = s
			}
		}
		if seen.Main != info.ID {
			t.Errorf("%s: main %d, want the phone's %d (the Mac's desktop): %+v", name, seen.Main, info.ID, seen)
		}
		for _, d := range seen.Displays {
			if slVD.vendor(d.ID) == slVDPlaceholderVendor {
				t.Errorf("%s: the placeholder %d still listed: %+v", name, d.ID, seen)
			}
		}
		cw, ch := slVDLiveCapture(t, info.ID)
		if cw != 0 && cw*h != ch*w {
			t.Errorf("%s: capture %d×%d is not the display's shape %d×%d", name, cw, ch, w, h)
		}
		fmt.Printf("ALONE %s: canvas %.0f×%.0f (%.4f) -> display %.0f×%.0f (%.4f) at %.0f,%.0f, %d× , main %v, capture %d×%d\n",
			name, pw, ph, pw/ph, info.Width, info.Height, info.Width/info.Height, info.X, info.Y, int(info.Scale), seen.Main == info.ID, cw, ch)
	}
	w, h := SlVDSize(pw, ph)
	cmd, in, sc, info := slVDLiveHelper(t, fmt.Sprintf("%g %g 0", pw, ph))
	check("first", info, w, h)
	// The keys bar shown, or the phone opened out: another shape takes
	// another display, which takes over (slVDMgr's way).
	nw, nh := SlVDSize(pw, ph-60)
	fmt.Fprintf(in, "{\"w\":%g,\"h\":%g}\n", pw, ph-60)
	if !sc.Scan() {
		t.Fatal("no answer")
	}
	var re slVDLiveLine
	_ = json.Unmarshal(sc.Bytes(), &re)
	if re.Error != ErrSlVDShape.Error() {
		t.Errorf("a new shape answered %s, want ErrSlVDShape", sc.Bytes())
	}
	cmd2, in2, _, info2 := slVDLiveHelper(t, fmt.Sprintf("%g %g 1", pw, ph-60))
	SlVDHandOver(info.ID, info2.ID)
	in.Close()
	_ = cmd.Wait()
	for end := time.Now().Add(4 * time.Second); time.Now().Before(end) && SlVDOnline(info.ID); {
		time.Sleep(50 * time.Millisecond)
	}
	if SlVDOnline(info.ID) {
		t.Errorf("the first %d still there", info.ID)
	}
	pw0, ph0 := pw, ph
	ph = ph - 60
	check("took over", info2, nw, nh)
	pw, ph = pw0, ph0
	start := time.Now()
	in2.Close()
	_ = cmd2.Wait()
	back := false
	for end := time.Now().Add(6 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if !SlVDOnline(info2.ID) && SlVDAnyOnline() {
			back = true
			break
		}
	}
	if !back {
		t.Fatalf("after the last went: online %v", slOnline())
	}
	if s, ok := slVDLook(); ok {
		t.Logf("after (%v): %+v", time.Since(start), s)
		fmt.Printf("ALONE after: displays %+v main %d, %v after close\n", s.Displays, s.Main, time.Since(start).Round(time.Millisecond))
		for _, d := range s.Displays {
			if slVD.vendor(d.ID) == slVDVendor {
				t.Errorf("one of ours still listed: %+v", s)
			}
		}
	}
}
