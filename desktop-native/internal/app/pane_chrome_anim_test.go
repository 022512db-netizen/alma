package app

import (
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
)

const paneAnimLongProse = "Windows sidebar and Lead mode panel open and close animations must hold conversation row widths steady so DirectWrite never re-wraps every visible paragraph on every single animation frame across left sidebar, Lead panel, artifact panel, and workspace dock transitions. Holding the settled row width for the entire animation ensures the wrapped paragraph height stays identical from frame zero through settle, avoiding per-frame line-break recomputation and scroll height churn even when full-width chat expands or narrows dramatically during panel slides."

func paneAnimAlmaApp(t *testing.T, chatWidth string, winW, winH int) (*App, *ui.Tester) {
	t.Helper()
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	a, ts := liveApp()
	t.Cleanup(a.Close)
	a.sidebarShown = true
	a.settingsTree = map[string]any{
		"ui": map[string]any{
			"chatWidth": chatWidth,
		},
	}
	d0, d1 := 0, 1
	ts.data.Messages = []api.Message{
		{
			ID:       "u1",
			ThreadID: "t1",
			Message: api.UIMessage{
				ID:   "u1",
				Role: "user",
				Parts: []api.Part{
					narrowPart(t, map[string]any{"type": "text", "text": "check sidebar animation smoothness"}),
				},
			},
			Metadata: api.Meta{Depth: &d0},
		},
		{
			ID:       "a1",
			ThreadID: "t1",
			Message: api.UIMessage{
				ID:   "a1",
				Role: "assistant",
				Parts: []api.Part{
					narrowPart(t, map[string]any{"type": "text", "state": "done", "text": paneAnimLongProse}),
				},
			},
			Metadata: api.Meta{Depth: &d1},
		},
	}

	// Wire Lead links for t1 so Lead panel can open/close cleanly.
	h := a.leadHub()
	ref := leadAlmaRef("t1")
	reply := "Working on verification"
	h.refs[ref] = &leadRef{
		ref: ref,
		links: &api.LeadLinks{
			Ref:  ref,
			Lead: &api.LeadInfo{Ref: ref, Title: "Main Lead", Goal: "Smooth Windows animations", Active: true},
			Children: []api.LeadChild{
				{Ref: "herdr:p1", N: 1, Agent: "pi", Kind: "herdr", Title: "Worker 1", State: "working", LastReply: &reply, UpdatedAt: time.Now().UnixMilli()},
			},
		},
	}

	// Bind workspace dock for t1 so artDock opens/closes cleanly.
	s := a.artS()
	s.lastCurrent = "t1"
	s.wsID, s.threadID = "ws1", "t1"
	s.tab = artTabOutputs

	tt := ui.NewTester(a.View, winW, winH)
	for i := 0; i < 6; i++ {
		tt.Frame()
		tt.Advance(250 * time.Millisecond)
	}
	tt.Frame()
	return a, tt
}

func paneFindProseRect(t *testing.T, tt *ui.Tester, exact string) ui.Rect {
	t.Helper()
	r, ok := tt.Find(exact)
	if !ok || r.W <= 0 || r.H <= 0 {
		t.Fatalf("could not find prose %q (ok=%v, rect=%+v)", exact, ok, r)
	}
	return r
}

func paneSettle(tt *ui.Tester) {
	for i := 0; i < 6; i++ {
		tt.Advance(200 * time.Millisecond)
		tt.Frame()
	}
}

// TestAlmaChatRowWidthHeldAcrossAllPanels verifies that opening and closing
// Left sidebar, Lead panel, Artifacts dock, and Artifact panel never re-wraps
// chat rows on every animation frame (both under default standard 820px chat
// width and full-width mode), and lands cleanly at the settled width.
func TestAlmaChatRowWidthHeldAcrossAllPanels(t *testing.T) {
	runCycle := func(t *testing.T, a *App, tt *ui.Tester, label string, toggle func(), expectConstantAcrossRest bool) {
		t.Helper()
		beforeR := paneFindProseRect(t, tt, paneAnimLongProse)
		revBefore := a.msgState().prose.Revision
		x2Before := x2CodeGen(false)

		toggle()
		tt.Frame()

		var animRects []ui.Rect
		for i := 0; i < 24; i++ {
			tt.Advance(time.Second / 60)
			if !a.pc.animating {
				continue
			}
			animRects = append(animRects, paneFindProseRect(t, tt, paneAnimLongProse))
		}
		paneSettle(tt)
		afterR := paneFindProseRect(t, tt, paneAnimLongProse)
		revAfter := a.msgState().prose.Revision
		x2After := x2CodeGen(false)

		if a.pc.animating {
			t.Fatalf("%s: pc.animating remained true after settle", label)
		}
		if len(animRects) < 3 {
			t.Fatalf("%s: captured only %d animating frames, expected animation to run", label, len(animRects))
		}
		if x2After != x2Before {
			t.Errorf("%s: light-mode x2CodeGen bumped from %d to %d during animation (paletteLight/paletteLightCanvas ping-pong)", label, x2Before, x2After)
		}
		// Wrapped paragraph height must match the settled height on EVERY
		// animation frame (zero per-frame text re-wrapping). Note that
		// Tester.Find returns the viewport-clipped visible rect, so while a
		// panel closes (main growing wider toward afterR.W) r.W is horizontally
		// clipped by the expanding list edge even though the row itself is laid
		// out at the full settled width (proven by constant wrapped r.H).
		// When narrowing (or standard width where row fits inside list), r.W
		// itself is unclipped and must also match afterR.W on every frame.
		checkUnclippedW := expectConstantAcrossRest || afterR.W <= beforeR.W+1.0
		for i, r := range animRects {
			if math.Abs(float64(r.H-afterR.H)) > 1.0 {
				t.Errorf("%s: animating frame %d prose height %.2f != settled height %.2f (re-wrapped! rects=%v)", label, i, r.H, afterR.H, animRects)
				break
			}
			if checkUnclippedW && math.Abs(float64(r.W-afterR.W)) > 1.0 {
				t.Errorf("%s: animating frame %d prose width %.2f != settled width %.2f (rects=%v)", label, i, r.W, afterR.W, animRects)
				break
			}
		}
		if expectConstantAcrossRest && math.Abs(float64(beforeR.W-afterR.W)) > 1.0 {
			t.Errorf("%s: standard-width prose changed between rest states: before=%.2f after=%.2f", label, beforeR.W, afterR.W)
		}
		if expectConstantAcrossRest && revAfter != revBefore {
			t.Errorf("%s: prose.Revision bumped from %d to %d despite width staying >= w5InlineImgMaxW", label, revBefore, revAfter)
		}
	}

	t.Run("standard chatWidth 820 on 1600px window", func(t *testing.T) {
		a, tt := paneAnimAlmaApp(t, "standard", 1600, 900)
		ref := leadAlmaRef("t1")

		runCycle(t, a, tt, "left-sidebar-close", func() { a.sidebarShown = false }, true)
		runCycle(t, a, tt, "left-sidebar-open", func() { a.sidebarShown = true }, true)
		runCycle(t, a, tt, "lead-panel-open", func() { a.leadHub().panelRef = ref }, true)
		runCycle(t, a, tt, "lead-panel-close", func() { a.leadHub().panelClose() }, true)
		runCycle(t, a, tt, "art-dock-open", func() { a.artOpen(artTabOutputs) }, true)
		runCycle(t, a, tt, "art-dock-close", func() { a.artSetOpen(false) }, true)
	})

	t.Run("full chatWidth on 1280px window", func(t *testing.T) {
		a, tt := paneAnimAlmaApp(t, "full", 1280, 900)
		ref := leadAlmaRef("t1")

		runCycle(t, a, tt, "left-sidebar-close", func() { a.sidebarShown = false }, false)
		runCycle(t, a, tt, "left-sidebar-open", func() { a.sidebarShown = true }, false)
		runCycle(t, a, tt, "lead-panel-open", func() { a.leadHub().panelRef = ref }, false)
		runCycle(t, a, tt, "lead-panel-close", func() { a.leadHub().panelClose() }, false)
		runCycle(t, a, tt, "art-dock-open", func() { a.artOpen(artTabOutputs) }, false)
		runCycle(t, a, tt, "art-dock-close", func() { a.artSetOpen(false) }, false)

		// Artifact panel width animation (apPanel animates width changes while open).
		a.apOpenArtifact(apArtifact{id: "art-1", typ: "code", title: "Demo", lang: "go", content: "package main"})
		tt.Frame()
		paneSettle(tt)
		runCycle(t, a, tt, "ap-panel-widen", func() { a.apS().width = 560 }, false)
		runCycle(t, a, tt, "ap-panel-narrow", func() { a.apS().width = 360 }, false)
	})
}

// TestPaneChromeMidAnimationReversalAndMultiPanel tests mid-animation toggle
// reversal, simultaneous multi-panel animations, and confirms no stale held
// width lingers once settled.
func TestPaneChromeMidAnimationReversalAndMultiPanel(t *testing.T) {
	a, tt := paneAnimAlmaApp(t, "full", 1280, 900)
	ref := leadAlmaRef("t1")
	restR := paneFindProseRect(t, tt, paneAnimLongProse)

	// Start opening Lead panel, then reverse halfway through back to closed.
	a.leadHub().panelRef = ref
	tt.Frame()
	for i := 0; i < 6; i++ {
		tt.Advance(time.Second / 60)
	}
	if !a.pc.animating {
		t.Fatal("expected pc.animating mid-open of Lead panel")
	}
	openHoldR := paneFindProseRect(t, tt, paneAnimLongProse)
	if openHoldR.W >= restR.W-100 {
		t.Fatalf("expected held width while Lead panel opens to narrow (~340px smaller): got %.2f vs rest %.2f", openHoldR.W, restR.W)
	}

	// Reverse back to closed mid-animation.
	a.leadHub().panelClose()
	tt.Frame()
	var revRects []ui.Rect
	for i := 0; i < 16; i++ {
		tt.Advance(time.Second / 60)
		if a.pc.animating {
			revRects = append(revRects, paneFindProseRect(t, tt, paneAnimLongProse))
		}
	}
	paneSettle(tt)
	settledBackR := paneFindProseRect(t, tt, paneAnimLongProse)
	if math.Abs(float64(settledBackR.W-restR.W)) > 1.0 {
		t.Fatalf("after reversal settle width = %.2f, want original rest width %.2f", settledBackR.W, restR.W)
	}
	for i, r := range revRects {
		if math.Abs(float64(r.H-restR.H)) > 1.0 {
			t.Errorf("reversal frame %d wrapped height = %.2f, want target %.2f", i, r.H, restR.H)
			break
		}
	}

	// Simultaneous multi-panel transition: close Left sidebar (266 -> 0) AND
	// open Lead panel (0 -> 340) together; net delta is -74px.
	a.sidebarShown = false
	a.leadHub().panelRef = ref
	tt.Frame()
	var multiRects []ui.Rect
	for i := 0; i < 24; i++ {
		tt.Advance(time.Second / 60)
		if a.pc.animating {
			multiRects = append(multiRects, paneFindProseRect(t, tt, paneAnimLongProse))
		}
	}
	paneSettle(tt)
	settledMultiR := paneFindProseRect(t, tt, paneAnimLongProse)
	if len(multiRects) < 3 {
		t.Fatalf("expected >= 3 animating frames during multi-panel transition, got %d", len(multiRects))
	}
	for i, r := range multiRects {
		if math.Abs(float64(r.H-settledMultiR.H)) > 1.0 {
			t.Errorf("multi-panel frame %d wrapped height = %.2f, want settled %.2f", i, r.H, settledMultiR.H)
			break
		}
	}

	// Once settled, dynamically resizing the window must immediately reflow
	// rows (proving no stale held width was left behind).
	tt.SetSize(1480, 900)
	tt.Frame()
	tt.Frame()
	resizedR := paneFindProseRect(t, tt, paneAnimLongProse)
	if math.Abs(float64((resizedR.W-settledMultiR.W)-200)) > 2.0 {
		t.Fatalf("post-settle resize grew prose by %.2f, want ~200 (settled=%.2f resized=%.2f)", resizedR.W-settledMultiR.W, settledMultiR.W, resizedR.W)
	}
}

// TestHerdrChatHoldsWidthAndKeepsCullActiveDuringPanelSlides verifies that
// Herdr chat holds transcript content width and keeps hdcCull active across
// Left sidebar, Lead panel, and Artifacts dock open/close animations instead
// of un-culling and re-wrapping all items on every animation frame.
func TestHerdrChatHoldsWidthAndKeepsCullActiveDuringPanelSlides(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))

	// Build a fake herdr chat backend with 40 turns (80 items) so hdcCull
	// actively culls off-screen items.
	srv := hdcTlPagedHost(t, 40, 80)
	a := New()
	defer a.Close()
	a.sidebarShown = true
	a.settingsTree = map[string]any{
		"ui": map[string]any{
			"chatWidth": "standard",
		},
	}
	a.current, a.cv.page = "", herdr.PaneRoute(herdr.LocalHostID, "p1")

	chatBackend := herdr.NewChatBackend(herdr.LocalHostID, srv.URL)
	pane := herdr.ChatPane{
		ID:           "p1",
		Title:        "pi",
		Agent:        "pi",
		SessionAgent: "pi",
		SessionID:    "s1",
		SessionKind:  "id",
		AgentStatus:  "idle",
		Cwd:          "/tmp/alma",
	}
	sel := &hdcSel{HostID: herdr.LocalHostID, Backend: chatBackend, Pane: pane}
	prevSel := hdcTestSelect
	hdcTestSelect = func(*App) *hdcSel { return sel }
	t.Cleanup(func() { hdcTestSelect = prevSel })

	reg := herdr.NewRegistry(srv.URL, nil, nil)
	reg.Refresh()
	t.Cleanup(reg.Close)
	a.hds.reg, a.hds.watched = reg, map[string]bool{}
	a.hds.fresh, a.hds.freshHost, a.hds.freshUntil = herdr.Pane{ID: "p1", Cwd: "/tmp/alma", Agent: "pi"}, herdr.LocalHostID, time.Now().Add(time.Minute)

	// Bind the Herdr dock so artDock opens/closes cleanly on this route.
	hdDock := &artState{hd: true, tab: artTabOutputs, width: artDefaultWidth, wsID: "ws1", wsPath: "/tmp/alma"}
	artStatesMu.Lock()
	artHdStates[a] = hdDock
	artStatesMu.Unlock()
	t.Cleanup(func() {
		artStatesMu.Lock()
		delete(artHdStates, a)
		artStatesMu.Unlock()
	})

	s := a.hdcSt()
	s.key = sel.HostID + ":" + sel.Pane.ID
	s.store = herdr.NewChatStore(chatBackend, sel.Pane.ID)
	s.store.Start()
	defer s.store.Stop()
	for i := 0; i < 300; i++ {
		if len(s.store.State().Items) >= 40 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(s.store.State().Items) < 40 {
		t.Fatalf("chat store loaded only %d items, want >= 40", len(s.store.State().Items))
	}

	// Wire Lead links for this herdr pane.
	ref := leadSelRef(sel)
	reply := "Working"
	a.leadHub().refs[ref] = &leadRef{
		ref: ref,
		links: &api.LeadLinks{
			Ref:  ref,
			Lead: &api.LeadInfo{Ref: ref, Title: "Herdr Lead", Goal: "Keep Herdr animations smooth", Active: true},
			Children: []api.LeadChild{
				{Ref: "herdr:p2", N: 1, Agent: "pi", Kind: "herdr", Title: "Subagent 1", State: "working", LastReply: &reply, UpdatedAt: time.Now().UnixMilli()},
			},
		},
	}

	tt := ui.NewTester(a.View, 1600, 900)
	for i := 0; i < 8; i++ {
		tt.Frame()
		tt.Advance(200 * time.Millisecond)
	}
	tt.Frame()

	ps := s.pane(sel)
	if !ps.cull.on {
		t.Fatalf("baseline hdcCull should be active on 80-item Herdr chat (key=%+v)", ps.cull.key)
	}
	baseCullW := ps.cull.key.w

	checkHerdrSlide := func(name string, toggle func()) {
		t.Helper()
		toggle()
		tt.Frame()
		animFrames := 0
		cullOffFrames := 0
		for i := 0; i < 24; i++ {
			tt.Advance(time.Second / 60)
			if !a.pc.animating {
				continue
			}
			animFrames++
			if !ps.cull.on {
				cullOffFrames++
			}
			if math.Abs(float64(ps.cull.key.w-baseCullW)) > 0.5 {
				t.Errorf("%s frame %d: cull content width drifted to %.2f, want %.2f", name, i, ps.cull.key.w, baseCullW)
				break
			}
		}
		paneSettle(tt)
		if animFrames < 3 {
			t.Fatalf("%s: only %d animating frames", name, animFrames)
		}
		if cullOffFrames > 0 {
			t.Errorf("%s: hdcCull turned off during %d/%d animating frames (rebuilding all items!)", name, cullOffFrames, animFrames)
		}
	}

	checkHerdrSlide("herdr-left-sidebar-close", func() { a.sidebarShown = false })
	checkHerdrSlide("herdr-left-sidebar-open", func() { a.sidebarShown = true })
	checkHerdrSlide("herdr-lead-panel-open", func() { a.leadHub().panelRef = ref })
	checkHerdrSlide("herdr-lead-panel-close", func() { a.leadHub().panelClose() })
	checkHerdrSlide("herdr-art-dock-open", func() { a.artOpen(artTabOutputs) })
	checkHerdrSlide("herdr-art-dock-close", func() { a.artSetOpen(false) })

	// Also test full-width Herdr chat (where column width DOES change from
	// before to after): hdcCull should rebuild at most ONCE on frame 1 and stay
	// active on every subsequent frame of the slide!
	a.settingsTree = map[string]any{"ui": map[string]any{"chatWidth": "full"}}
	paneSettle(tt)
	tt.Frame()
	if !ps.cull.on {
		t.Fatal("full-width Herdr baseline hdcCull should be active")
	}

	a.leadHub().panelRef = ref
	tt.Frame()
	fullAnimFrames, fullCullOnFrames := 0, 0
	var heldW float32
	for i := 0; i < 24; i++ {
		tt.Advance(time.Second / 60)
		if !a.pc.animating {
			continue
		}
		fullAnimFrames++
		if heldW == 0 {
			heldW = ps.cull.key.w
		} else if math.Abs(float64(ps.cull.key.w-heldW)) > 0.5 {
			t.Errorf("full-width herdr lead open frame %d: content width changed %.2f -> %.2f", i, heldW, ps.cull.key.w)
			break
		}
		if ps.cull.on {
			fullCullOnFrames++
		}
	}
	paneSettle(tt)
	if fullAnimFrames < 4 {
		t.Fatalf("full-width herdr lead open: only %d animating frames", fullAnimFrames)
	}
	if fullCullOnFrames < fullAnimFrames-1 {
		t.Errorf("full-width herdr lead open: hdcCull active on only %d/%d animating frames (want at least %d)", fullCullOnFrames, fullAnimFrames, fullAnimFrames-1)
	}
	if ps.cull.key.w <= 0 {
		t.Fatal("invalid settled cull width")
	}
}

// TestPaneChromeReduceMotionAndDragResize verifies that ReduceMotion jumps
// directly without holding stale widths and user drag-resizing bypasses
// animation width holding so rows track the dragged width immediately.
func TestPaneChromeReduceMotionAndDragResize(t *testing.T) {
	a, tt := paneAnimAlmaApp(t, "full", 1280, 900)
	ref := leadAlmaRef("t1")

	// ReduceMotion: toggling panels must settle immediately with pc.animating == false.
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	beforeR := paneFindProseRect(t, tt, paneAnimLongProse)
	a.leadHub().panelRef = ref
	tt.Frame()
	tt.Frame()
	if a.pc.animating {
		t.Fatal("pc.animating should be false under ReduceMotion")
	}
	afterR := paneFindProseRect(t, tt, paneAnimLongProse)
	if math.Abs(float64((beforeR.W-afterR.W)-leadPanelW)) > 2.0 {
		t.Fatalf("ReduceMotion lead open narrowed prose by %.2f, want ~%.0f", beforeR.W-afterR.W, float32(leadPanelW))
	}

	// Drag-resizing left sidebar: pc.animating stays false and rows reflow live.
	tt.SetPreferences(ui.Preferences{})
	a.leadHub().panelClose()
	paneSettle(tt)
	w0 := paneFindProseRect(t, tt, paneAnimLongProse).W
	a.sb.resizing = true
	a.sb.width = 360
	tt.Frame()
	tt.Frame()
	if a.pc.animating {
		t.Fatal("pc.animating should be false while user is drag-resizing sidebar")
	}
	w1 := paneFindProseRect(t, tt, paneAnimLongProse).W
	if w1 >= w0-50 {
		t.Fatalf("sidebar drag-resize did not reflow prose live: before=%.2f after=%.2f", w0, w1)
	}
	a.sb.resizing = false
}

// TestX2ThemeGenStableAcrossLightCanvas verifies that calling x2ThemeSync with
// paletteLight (View) and paletteLightCanvas (main/hdcMarkdown/mzUser) never
// ping-pongs x2CodeGen twice per frame.
func TestX2ThemeGenStableAcrossLightCanvas(t *testing.T) {
	a := New()
	defer a.Close()
	a.x2ThemeSync(paletteLight)
	gen0 := x2CodeGen(false)
	for i := 0; i < 10; i++ {
		a.x2ThemeSync(paletteLight)
		if got := a.x2ThemeGen(canvasPalette(paletteLight)); got != gen0 {
			t.Fatalf("iter %d: x2ThemeGen(paletteLightCanvas) bumped %d -> %d", i, gen0, got)
		}
		if got := x2CodeGen(false); got != gen0 {
			t.Fatalf("iter %d: x2CodeGen(false) bumped %d -> %d", i, gen0, got)
		}
	}
}
