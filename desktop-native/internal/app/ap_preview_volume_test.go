package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Discord: Kotori0629 — right-sidebar MP4/media preview had only a mute toggle
// with no volume percentage slider; verify state parsing, JS command protocol,
// and UI percentage readout / mute interaction.
func TestApMediaVolumeStateAndControls(t *testing.T) {
	if !strings.Contains(apMediaPost, "c === 'vol'") || !strings.Contains(apMediaPost, "m.volume") {
		t.Fatalf("apMediaPost missing vol command/reporting")
	}

	a, _ := liveApp()
	pv := &apPrev{key: "ws\x00demo.mp4", kind: artKindVideo}
	a.apPrevMsg(pv, "m:12.50:60.00:1:0:0.45")
	if pv.cur != 12.5 || pv.dur != 60 || !pv.playing || pv.muted || !pv.volSet || pv.vol != 0.45 {
		t.Fatalf("parsed 5-field media msg = %+v", pv)
	}

	// Backwards-compatible 4-field message preserves existing volume.
	a.apPrevMsg(pv, "m:15.00:60.00:0:1")
	if pv.cur != 15 || pv.playing || !pv.muted || pv.vol != 0.45 {
		t.Fatalf("parsed 4-field media msg = %+v", pv)
	}

	// Unmuted 45% renders "45%"; muted renders "0%"; unset defaults to "100%".
	pvFresh := &apPrev{key: "ws\x00fresh.mp4", kind: artKindVideo, web: &apWeb{}}
	tt := ui.NewTester(func(c *ui.Context) {
		a.apMediaView(c, a.palette(c), pvFresh, true)
	}, 480, 320)
	tt.Frame()
	if !tt.HasText("100%") {
		t.Fatalf("default media preview missing 100%% volume label: %v", tt.Texts())
	}

	a.apPrevMsg(pvFresh, "m:5.00:30.00:1:0:0.35")
	tt.Frame()
	if !tt.HasText("35%") {
		t.Fatalf("35%% volume label missing: %v", tt.Texts())
	}

	a.apPrevMsg(pvFresh, "m:5.00:30.00:1:1:0.35")
	tt.Frame()
	if !tt.HasText("0%") {
		t.Fatalf("muted volume should render 0%%: %v", tt.Texts())
	}
}
