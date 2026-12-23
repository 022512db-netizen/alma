//go:build e2e

package app

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// The sample plugin testdata/plugins/plp-sample puts a button in the
// composer's row whose click toggles the plugin's panel and tells its page
// the thread; what the page posts comes back on the button's tooltip.

func plpE2ETooltip() string {
	for _, it := range qwPlItems {
		if it.PluginID == "plp-sample" && it.Button {
			return it.Tooltip
		}
	}
	return ""
}

// TestE2EPlpPanel: the real server's plugin host to this app and back. The
// page itself, in a real engine, is TestZ3RealPluginPanel's.
func TestE2EPlpPanel(t *testing.T) {
	base := qwE2ESeed(t)
	f2PlE2EReset(t)
	c := api.NewClient(base)
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 800)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "connect", 20*time.Second, tt, func() bool { return a.connected && len(a.models) > 0 && a.defaultModel != "" })
	e := &f2PlE2E{t: t, a: a, tt: tt, p: p, c: c, ctx: context.Background(), shots: "light"}
	a.send("Say hi")
	qwE2EWaitReply(t, a, p, tt)
	p.until(t, "the button", 15*time.Second, tt, func() bool { return tt.HasText("PLP open") })
	thread := a.current
	s := a.artS()
	const id = "plp-sample:notes"
	defer func() {
		if t.Failed() {
			t.Logf("dock open %v tab %q owner %q ws %q thread %q; panels %d tabs %v webs %d; tooltip %q", s.open, s.tab, a.artOwner(), s.wsID, s.threadID,
				len(a.nwRoot().plp.panels), a.plp.tabs, len(a.plp.webs), plpE2ETooltip())
		}
	}()

	// The dock mounts and drops its contents on the frame clock, which only
	// Advance moves.
	wait := func(what string, cond func() bool) {
		t.Helper()
		p.until(t, what, 15*time.Second, tt, func() bool {
			tt.Advance(16 * time.Millisecond)
			return cond()
		})
	}

	brPlE2EClick(t, tt, "PLP open")
	wait("the panel", func() bool { return s.open && s.tab == plpTabPrefix+id && a.plp.webs[id] != nil })
	pw := a.plp.webs[id]
	wait("the click's thread", func() bool { return len(pw.wait) == 1 })
	if want := `{"thread":"` + thread + `"}`; string(pw.wait[0]) != want {
		t.Errorf("the page was told %s, want %s", pw.wait[0], want)
	}
	e.pause(600 * time.Millisecond)
	e.shot("plp-panel")

	// As the page posts it: the plugin hears it and answers.
	go a.plpSend(id, `{"add":"milk"}`)
	wait("the plugin heard the page", func() bool { return plpE2ETooltip() == `PLP got {"add":"milk"}` })
	wait("the answer", func() bool { return len(pw.wait) == 2 })
	if got := string(pw.wait[1]); got != `{"saved":{"add":"milk"}}` {
		t.Errorf("the answer is %s", got)
	}

	// The workspace the dock binds to doesn't take the tab away.
	e.pause(2 * time.Second)
	if !s.open || s.tab != plpTabPrefix+id {
		t.Errorf("after the bind: open %v, tab %q", s.open, s.tab)
	}

	e.run("plp-sample.redraw")
	wait("the new page", func() bool { return a.plpPanel(id) != nil && a.plpPanel(id).Title == "PLP notes 2" })
	if pw.gen != 2 {
		t.Errorf("loaded %d times, want 2", pw.gen)
	}

	// The button again closes it, and the dock it opened.
	brPlE2EClick(t, tt, plpE2ETooltip())
	wait("closed", func() bool { return !s.open && len(a.plp.tabs) == 0 })

	// Disposed while shown.
	brPlE2EClick(t, tt, plpE2ETooltip())
	wait("open again", func() bool { return s.open && s.tab == plpTabPrefix+id })
	e.run("plp-sample.drop")
	wait("gone with the panel", func() bool { return !s.open && a.plpPanel(id) == nil && len(a.plp.webs) == 0 })
}
