package app

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func TestParseDesktopMemLimit(t *testing.T) {
	env := func(m map[string]string) func(string) string {
		return func(k string) string { return m[k] }
	}
	if got := parseDesktopMemLimit(env(nil)); got != defaultDesktopMemLimitBytes {
		t.Fatalf("default = %d, want %d", got, defaultDesktopMemLimitBytes)
	}
	if got := parseDesktopMemLimit(env(map[string]string{"GOMEMLIMIT": "256MiB"})); got != 0 {
		t.Fatalf("with GOMEMLIMIT = %d, want 0", got)
	}
	if got := parseDesktopMemLimit(env(map[string]string{"ALMA_DESKTOP_MEMLIMIT": "768"})); got != 768<<20 {
		t.Fatalf("custom MiB = %d, want %d", got, int64(768<<20))
	}
	for _, off := range []string{"0", "off", "OFF"} {
		if got := parseDesktopMemLimit(env(map[string]string{"ALMA_DESKTOP_MEMLIMIT": off})); got != 0 {
			t.Fatalf("disable (%q) = %d, want 0", off, got)
		}
	}
	if got := parseDesktopMemLimit(env(map[string]string{"ALMA_DESKTOP_MEMLIMIT": "bad"})); got != defaultDesktopMemLimitBytes {
		t.Fatalf("invalid = %d, want default %d", got, defaultDesktopMemLimitBytes)
	}
}

func TestDesktopShouldReleaseHeap(t *testing.T) {
	const mb = 1 << 20
	if desktopShouldReleaseHeap(10*mb, 40*mb, 20*mb) {
		t.Fatal("small heap should not trigger release")
	}
	if !desktopShouldReleaseHeap(33*mb, 40*mb, 20*mb) {
		t.Fatal("free > 32 MiB should trigger release")
	}
	if !desktopShouldReleaseHeap(4*mb, 140*mb, 50*mb) {
		t.Fatal("uncollected dead slack should trigger release")
	}
	if desktopShouldReleaseHeap(4*mb, 140*mb, 100*mb) {
		t.Fatal("mostly live heap should not trigger release")
	}
}

func TestPicCacheTrim(t *testing.T) {
	pics := map[string]*cvTeamPic{}
	for i := range 5 {
		p := &cvTeamPic{data: make([]byte, 100)}
		picCacheTouch(p)
		pics[fmt.Sprintf("k%d", i)] = p
	}
	// Protect k0 (oldest) via keep predicate and refresh k1 so k2/k3 are evicted first.
	picCacheTouch(pics["k1"])
	picCacheTrim(pics, func(k string) bool { return k == "k0" }, 3, 1000)
	if len(pics) != 3 {
		t.Fatalf("len = %d, want 3", len(pics))
	}
	for _, want := range []string{"k0", "k1", "k4"} {
		if _, ok := pics[want]; !ok {
			t.Fatalf("expected %s to be retained, got keys %v", want, pics)
		}
	}

	// Byte cap eviction.
	picCacheTrim(pics, func(k string) bool { return k == "k0" }, 10, 200)
	if len(pics) != 2 {
		t.Fatalf("after byte cap len = %d, want 2", len(pics))
	}
	if _, ok := pics["k0"]; !ok {
		t.Fatal("protected key k0 was evicted")
	}
}

func TestPruneThreadCachesAndIdleSubRuns(t *testing.T) {
	a := &App{
		current: "t-active",
		msgUI: msgUIState{
			derived:  map[string]*msgDerived{"m1": {}, "m2": {}},
			failed:   map[string]string{"m1": "err", "m2": "err"},
			compact:  map[string]bool{"m1": true, "m2": true},
			segs:     map[string]*msgSegState{"m1-activity-0": {}, "m2-activity-0": {}},
			collapse: map[string]*msgCollapseState{"m1/think": {}, "tc1/detail": {}, "m2/think": {}},
			rows:     map[string]bool{"tc1": true, "tc2": true},
		},
		tk: tkState{
			acp: map[string]*tkACPList{"t-evict\x00p1": {}, "t-active\x00p1": {}},
		},
	}
	x1ArtCaches[a] = map[string]*x1ArtCache{"m1": {}, "m2": {}}
	msgCullW[a] = map[string]*msgCullRow{"m1/tool": {}, "m2/tool": {}}
	w6Fields["t-evict"] = &w6DotField{}
	w6Fields["t-active"] = &w6DotField{}
	t.Cleanup(func() {
		delete(x1ArtCaches, a)
		delete(msgCullW, a)
		delete(w6Fields, "t-evict")
		delete(w6Fields, "t-active")
		delete(msgToolStores, a)
	})

	mt := a.msgTools()
	mt.subs["sub-done-evict"] = &msgSubRun{threadID: "t-evict", streaming: false}
	mt.subs["sub-stream-evict"] = &msgSubRun{threadID: "t-evict", streaming: true}
	mt.subs["sub-active"] = &msgSubRun{threadID: "t-active", streaming: false}
	mt.subLoaded["t-evict"] = true
	mt.liveAt["t-evict"] = time.Now()
	for i := range maxIdleSubRuns + 10 {
		mt.subs[fmt.Sprintf("sub-idle-%d", i)] = &msgSubRun{threadID: fmt.Sprintf("t-other-%d", i), streaming: false}
	}

	ts := &threadState{
		id: "t-evict",
		data: &api.ThreadWithMessages{
			Messages: []api.Message{{
				ID: "m1",
				Message: api.UIMessage{
					Parts: []api.Part{{ToolCallID: "tc1"}},
				},
			}},
		},
	}
	a.pruneThreadCaches("t-evict", ts)

	if _, ok := a.msgUI.derived["m1"]; ok {
		t.Fatal("m1 derived not pruned")
	}
	if _, ok := a.msgUI.derived["m2"]; !ok {
		t.Fatal("m2 derived should remain")
	}
	if _, ok := a.msgUI.segs["m1-activity-0"]; ok {
		t.Fatal("m1 segs not pruned")
	}
	if _, ok := a.msgUI.collapse["m1/think"]; ok {
		t.Fatal("m1 collapse not pruned")
	}
	if _, ok := a.msgUI.collapse["tc1/detail"]; ok {
		t.Fatal("tc1 detail collapse not pruned")
	}
	if _, ok := a.msgUI.rows["tc1"]; ok {
		t.Fatal("tc1 row not pruned")
	}
	if _, ok := x1ArtCaches[a]["m1"]; ok {
		t.Fatal("m1 x1ArtCache not pruned")
	}
	if _, ok := msgCullW[a]["m1/tool"]; ok {
		t.Fatal("m1 msgCullW not pruned")
	}
	if _, ok := a.tk.acp["t-evict\x00p1"]; ok {
		t.Fatal("t-evict acp slash cache not pruned")
	}
	if _, ok := a.tk.acp["t-active\x00p1"]; !ok {
		t.Fatal("t-active acp slash cache should remain")
	}
	if _, ok := w6Fields["t-evict"]; ok {
		t.Fatal("w6Fields for evicted thread not pruned")
	}
	if _, ok := mt.subs["sub-done-evict"]; ok {
		t.Fatal("finished subagent run for evicted thread not pruned")
	}
	if _, ok := mt.subs["sub-stream-evict"]; !ok {
		t.Fatal("streaming subagent run must not be pruned")
	}
	if _, ok := mt.subs["sub-active"]; !ok {
		t.Fatal("active thread subagent run must not be pruned")
	}
	idleCount := 0
	for _, r := range mt.subs {
		if !r.streaming && r.threadID != "t-active" {
			idleCount++
		}
	}
	if idleCount > maxIdleSubRuns {
		t.Fatalf("idle subagent runs = %d, want <= %d", idleCount, maxIdleSubRuns)
	}
}

func TestCleanupAppCaches(t *testing.T) {
	a := &App{}
	powerCancelled, awakeReleased, ttsCancelled := false, false, false
	fa6PowerStates.Store(a, &fa6PowerState{
		cancel:       func() { powerCancelled = true },
		awakeRelease: func() { awakeReleased = true },
	})
	w4TtsHubs.Store(a, &w4TtsHub{cancel: func() { ttsCancelled = true }})
	tgsStates.Store(a, &tgsState{
		almaTimer:  time.AfterFunc(time.Hour, func() {}),
		herdrTimer: time.AfterFunc(time.Hour, func() {}),
	})
	daemonAppStates.Store(a, "x")
	fa6CapHosts.Store(a, "y")
	k2UpdHosts.Store(a, "z")
	bpgStates[a] = &bpgState{inputs: map[string]*bpgInput{}, widgets: map[string]*bpgWidget{}, heights: map[string]float32{}}
	x1ArtCaches[a] = map[string]*x1ArtCache{"m1": {}}

	a.cleanupAppCaches()

	if !powerCancelled || !awakeReleased || !ttsCancelled {
		t.Fatalf("expected callbacks to run: power=%v awake=%v tts=%v", powerCancelled, awakeReleased, ttsCancelled)
	}
	for name, m := range map[string]*struct{ loaded bool }{
		"fa6PowerStates":  {func() bool { _, ok := fa6PowerStates.Load(a); return ok }()},
		"w4TtsHubs":       {func() bool { _, ok := w4TtsHubs.Load(a); return ok }()},
		"tgsStates":       {func() bool { _, ok := tgsStates.Load(a); return ok }()},
		"daemonAppStates": {func() bool { _, ok := daemonAppStates.Load(a); return ok }()},
		"fa6CapHosts":     {func() bool { _, ok := fa6CapHosts.Load(a); return ok }()},
		"k2UpdHosts":      {func() bool { _, ok := k2UpdHosts.Load(a); return ok }()},
	} {
		if m.loaded {
			t.Errorf("%s entry leaked after cleanupAppCaches", name)
		}
	}
	if _, ok := bpgStates[a]; ok {
		t.Error("bpgStates entry leaked")
	}
	if _, ok := x1ArtCaches[a]; ok {
		t.Error("x1ArtCaches entry leaked")
	}
}

func TestApServerAndVisualCacheBounds(t *testing.T) {
	srv := &apServer{base: "http://127.0.0.1:1/tok"}
	for i := range apMaxPages + 20 {
		srv.pageURL(fmt.Sprintf("<html>page-%d</html>", i))
	}
	if got := len(srv.pages); got != apMaxPages {
		t.Fatalf("apServer.pages len = %d, want %d", got, apMaxPages)
	}
	for i := range apMaxDirs + 20 {
		srv.absPageURLOn(nil, fmt.Sprintf("/tmp/dir-%d/index.html", i))
	}
	if got := len(srv.dirs); got != apMaxDirs {
		t.Fatalf("apServer.dirs len = %d, want %d", got, apMaxDirs)
	}

	origSvg := apSvgCaches
	origMer := apMermaidCaches
	apSvgCaches = map[string]*apSvgCache{}
	apMermaidCaches = map[string]*apMermaidCache{}
	t.Cleanup(func() {
		apSvgCaches = origSvg
		apMermaidCaches = origMer
	})
	for i := range apMaxSvgCaches + 15 {
		k := fmt.Sprintf("svg-%d", i)
		apSvgCaches[k] = &apSvgCache{used: uint64(i + 1)}
		apTrimSvgCaches(k)
	}
	if got := len(apSvgCaches); got != apMaxSvgCaches {
		t.Fatalf("apSvgCaches len = %d, want %d", got, apMaxSvgCaches)
	}
	for i := range apMaxMermaidCaches + 15 {
		k := fmt.Sprintf("mer-%d", i)
		apMermaidCaches[k] = &apMermaidCache{used: uint64(i + 1)}
		apTrimMermaidCaches(k)
	}
	if got := len(apMermaidCaches); got != apMaxMermaidCaches {
		t.Fatalf("apMermaidCaches len = %d, want %d", got, apMaxMermaidCaches)
	}
}

func TestBpgHdcPaneAndQwPaCacheBounds(t *testing.T) {
	a := &App{}
	t.Cleanup(func() { delete(bpgStates, a) })

	st := a.bpg()
	for i := range bpgMaxHeights + 30 {
		st.setHeight(fmt.Sprintf("h-%d", i), float32(100+i))
	}
	if got := len(st.heights); got != bpgMaxHeights {
		t.Fatalf("bpg heights len = %d, want %d", got, bpgMaxHeights)
	}
	for i := range bpgMaxInputs + 20 {
		pt := &api.Part{Input: json.RawMessage(fmt.Sprintf(`{"title":"t-%d"}`, i))}
		a.bpgParse(fmt.Sprintf("in-%d", i), pt)
	}
	if got := len(st.inputs); got != bpgMaxInputs {
		t.Fatalf("bpg inputs len = %d, want %d", got, bpgMaxInputs)
	}

	mkSel := func(id string) *hdcSel {
		s := &hdcSel{HostID: "h"}
		s.Pane.ID = id
		return s
	}
	hs := &hdcState{
		panes: map[string]*hdcPaneSt{},
		kept:  []*herdr.ChatStore{{PaneID: "p-kept"}},
		key:   "h:p-active",
	}
	hs.pane(mkSel("p-active"))
	hs.pane(mkSel("p-kept"))
	effPane := hs.pane(mkSel("p-eff"))
	effPane.effects = map[string]*hdcEffect{"run": {}}
	for i := range maxHdcPanes + 15 {
		hs.pane(mkSel(fmt.Sprintf("p-%d", i)))
	}
	if got := len(hs.panes); got != maxHdcPanes {
		t.Fatalf("hdcState.panes len = %d, want %d", got, maxHdcPanes)
	}
	for _, preserved := range []string{"h:p-active", "h:p-kept", "h:p-eff"} {
		if _, ok := hs.panes[preserved]; !ok {
			t.Fatalf("expected %s to survive trimPanes", preserved)
		}
	}

	r := &qwPaRunner{pics: map[string]*qwPaPic{}}
	for i := range picCacheMaxEntries + 10 {
		k := fmt.Sprintf("pic-%d", i)
		r.pics[k] = &qwPaPic{data: make([]byte, 16), used: uint64(i + 1)}
		r.trimPics(k)
	}
	if got := len(r.pics); got != picCacheMaxEntries {
		t.Fatalf("qwPaRunner.pics len = %d, want %d", got, picCacheMaxEntries)
	}
}

func TestTkSlashLoadIgnoresURLsAndPaths(t *testing.T) {
	a := &App{
		client: &api.Client{},
		tk: tkState{
			acp: map[string]*tkACPList{},
		},
	}
	// Non-command slashes must not start plugin/ACP command fetches.
	for _, txt := range []string{
		"https://example.com/foo/bar",
		"check src/internal/app/main.go",
		"a/b/c",
		"already picked /cmd and kept typing",
	} {
		a.tkSlashLoad("main", txt)
		if a.tk.plugGet || !a.tk.plugAt.IsZero() {
			t.Fatalf("tkSlashLoad(%q) unexpectedly triggered plugin/ACP load", txt)
		}
	}
}

func TestTgsStateCacheBounds(t *testing.T) {
	st := &tgsState{}
	for i := range tgsMaxAsked + 50 {
		st.markAskedLocked(fmt.Sprintf("k-%d", i))
	}
	if got := len(st.asked); got != tgsMaxAsked {
		t.Fatalf("tgsState.asked len = %d, want %d", got, tgsMaxAsked)
	}
	for i := range tgsMaxCache + 50 {
		st.putLocked(fmt.Sprintf("c-%d", i), api.ToolGroupSummaryText{En: fmt.Sprintf("sum-%d", i)})
	}
	if got := len(st.cache); got != tgsMaxCache {
		t.Fatalf("tgsState.cache len = %d, want %d", got, tgsMaxCache)
	}
	if _, ok := st.cache["c-0"]; ok {
		t.Fatal("oldest tgs cache entry c-0 should have been evicted")
	}
	if _, ok := st.cache[fmt.Sprintf("c-%d", tgsMaxCache+49)]; !ok {
		t.Fatal("newest tgs cache entry should be retained")
	}
}
