//go:build e2e

package app

// Add computer… and Manage computers… against a fake remote Alma: the
// pairing link names a loopback relay whose host forwards everything to a
// faked herdr, so the added computer's agents arrive through the E2E
// tunnel and the loopback proxy, as origin's herdr-remote does.

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func TestE2EHdmComputers(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	if err := api.NewClient(base).UpdateSettings(context.Background(), map[string]any{
		"onboarding": map[string]any{"dismissed": true, "permissionsDismissed": true},
	}); err != nil {
		t.Fatal(err)
	}
	s := &hoStore{path: filepath.Join(t.TempDir(), hoHostsFile), sealer: hoE2ESealer{}, now: time.Now}
	prev := hoStoreFn
	hoStoreFn = func() *hoStore { return s }
	defer func() { hoStoreFn = prev }()

	local := hdsFakeHerdr(t)
	remoteHerdr := hdsFakeHerdr(t)
	relay, stop := herdr.RemoteFakeHost(hoE2ECode, remoteHerdr)
	defer stop()
	link := hoE2ELink(relay, hoE2ECode)

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	a.hdsConnect(local)
	a.Connect(base)
	t.Cleanup(a.Close)
	e := &artE2E{a: a, tt: tt, p: p, base: base}
	e.settle(t, "connect", func() bool { return a.connected && a.threadsReady && a.hds.reg != nil })
	click := func(s string) {
		t.Helper()
		if err := tt.Click(s); err != nil {
			t.Fatal(err)
		}
	}
	click("Herdr")
	e.wait(t, "local live", func() bool {
		sel := a.hdsSelected()
		return sel.Store != nil && sel.State.Live && len(sel.State.Snapshot.Panes) == 5
	})
	e.idle(600 * time.Millisecond)

	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		name := func(n string) string {
			if dark {
				return "dark-" + n
			}
			return "light-" + n
		}
		// The host menu: Add is enabled (the keychain stand-in works).
		click("This Mac")
		e.idle(500 * time.Millisecond)
		shot(t, tt, name("1-menu"))
		if tt.HasText("Manage computers…") {
			t.Error("with this computer alone, the chip's menu offers Manage computers…")
		}
		click("Add computer…")
		e.idle(600 * time.Millisecond)
		if !a.hds.hdm.adding {
			t.Fatal("Add computer did not open")
		}
		shot(t, tt, name("2-add-empty"))
		if dark {
			tt.Key(0, ui.KeyEscape)
			e.idle(500 * time.Millisecond)
			break
		}
		// A link that is not a pairing link fails the check in place.
		tt.Type("alma://connect?nope")
		e.idle(100 * time.Millisecond)
		click("Add")
		e.wait(t, "bad link error", func() bool { return a.hds.hdm.addErr != "" && !a.hds.hdm.addBusy })
		e.idle(300 * time.Millisecond)
		shot(t, tt, name("3-add-error"))
		if !a.hds.hdm.adding {
			t.Fatal("the dialog closed on a bad link")
		}
		a.hds.hdm.addLink, a.hds.hdm.addName = link, "Studio"
		e.idle(100 * time.Millisecond)
		click("Add")
		e.wait(t, "added", func() bool { return !a.hds.hdm.adding })
		hosts := s.list()
		if len(hosts) != 1 || hosts[0].Label != "Studio" {
			t.Fatalf("saved hosts %+v", hosts)
		}
		id := hosts[0].ID
		e.wait(t, "remote live", func() bool {
			sel := a.hdsSelected()
			return sel.Host != nil && sel.Host.ID == id && sel.Store != nil && sel.State.Live && len(sel.State.Snapshot.Panes) == 5
		})
		e.idle(1500 * time.Millisecond)
		tt.Move(900, 780)
		e.idle(300 * time.Millisecond)
		shot(t, tt, name("4-remote-agents"))
		if st, _ := hdmRemote().Status(id); st.State != herdr.TunnelReady {
			t.Errorf("tunnel %+v", st)
		}

		// Computers: a modal dialog of rows, each a button that opens its
		// computer, the name text (not a field) until Rename….
		click("Studio")
		e.idle(500 * time.Millisecond)
		click("This Mac") // back to this computer, so a row's press shows
		e.wait(t, "local again", func() bool { return a.hds.reg.State().Selected == herdr.LocalHostID })
		e.idle(600 * time.Millisecond)
		chip, ok := tt.Find("This Mac")
		if !ok {
			t.Fatal("no chip")
		}
		openManage := func(why string) {
			t.Helper()
			click("This Mac")
			e.idle(500 * time.Millisecond)
			click("Manage computers…")
			e.idle(600 * time.Millisecond)
			if !a.hds.hdm.managing {
				t.Fatalf("Manage did not open (%s)", why)
			}
		}
		openManage("first")
		// A dialog, not a popover by the chip: centred in the window, with
		// the title, the row and Done inside a 340pt panel.
		title := tt.FindAll("Computers")
		var done ui.Rect // the button, not its text
		okDone := false
		for _, r := range tt.FindAll("Done") {
			if r.H > done.H {
				done, okDone = r, true
			}
		}
		if len(title) == 0 || !okDone {
			t.Fatalf("Computers dialog: title %v, Done %v", title, okDone)
		}
		ti := title[len(title)-1]
		const winW, winH = 1280, 820
		if mid := ti.X + (done.X+done.W-ti.X)/2; mid < winW/2-4 || mid > winW/2+4 {
			t.Errorf("the dialog is not centred: spans %.0f…%.0f, middle %.0f", ti.X, done.X+done.W, mid)
		}
		// 340 less the padding and the panel's 1pt border.
		if w := done.X + done.W - ti.X; w < hdmManageW-2*hdmManagePad-4 || w > hdmManageW-2*hdmManagePad {
			t.Errorf("content width %.0f, want %d", w, hdmManageW-2*hdmManagePad)
		}
		if ti.Y < winH/4 || done.Y > winH*3/4 {
			t.Errorf("the dialog is not centred vertically: %.0f…%.0f", ti.Y, done.Y+done.H)
		}
		if math.Abs(float64(done.H-28)) > 0.5 {
			t.Errorf("Done is %.1fpt tall, want 28", done.H)
		}
		// Modal behaviour, in both themes: Tab stays inside, Escape and a
		// press on the backdrop close it.
		for _, d := range []bool{false, true} {
			tt.SetDark(d)
			themed := func(n string) string { return map[bool]string{false: "light-", true: "dark-"}[d] + n }
			if d {
				openManage("dark")
			}
			// Tab goes round the dialog's controls only: the row, its trash,
			// Done — never the sidebar or the chat behind.
			inside := []string{"Studio", "Forget", "Done"}
			var order []string
			for i := 0; i < 7; i++ {
				tt.Key(0, ui.KeyTab)
				e.idle(60 * time.Millisecond)
				// The row first: Focused("Forget") also holds while the row
				// around the trash has the focus.
				at := ""
				for _, l := range inside {
					if tt.Focused(l) {
						at = l
						break
					}
				}
				if at == "" {
					t.Fatalf("Tab %d left the dialog (order so far %v)", i+1, order)
				}
				order = append(order, at)
				if at == "Forget" && i < 3 {
					shot(t, tt, themed("5c-focus-trash"))
				}
			}
			t.Logf("focus order: %v", order)
			for _, l := range inside {
				if !strings.Contains(strings.Join(order, " "), l) {
					t.Errorf("Tab never reached %q: %v", l, order)
				}
			}
			tt.Key(ui.Shift, ui.KeyTab)
			e.idle(60 * time.Millisecond)
			if !tt.Focused("Studio") && !tt.Focused("Forget") && !tt.Focused("Done") {
				t.Error("Shift-Tab left the dialog")
			}
			// Escape closes it.
			tt.Key(0, ui.KeyEscape)
			e.idle(500 * time.Millisecond)
			if a.hds.hdm.managing {
				t.Error("Escape left Computers open")
			}
			shot(t, tt, themed("5d-esc-closed"))
			// The backdrop takes a press: on the chip behind it, the press
			// closes the dialog and does not reach the chip.
			openManage("backdrop")
			tt.ClickAt(chip.X+chip.W/2, chip.Y+chip.H/2)
			e.idle(500 * time.Millisecond)
			if a.hds.hdm.managing {
				t.Error("a press on the backdrop left Computers open")
			}
			if a.hds.hostMenu {
				t.Error("a press on the backdrop reached the chip behind it (its menu opened)")
			}
			shot(t, tt, themed("5e-backdrop-closed"))
		}
		tt.SetDark(false)
		openManage("look")
		for _, d := range []bool{false, true} {
			tt.SetDark(d)
			e.idle(300 * time.Millisecond)
			shot(t, tt, map[bool]string{false: "light-5-manage", true: "dark-5-manage"}[d])
		}
		tt.SetDark(false)
		if tt.HasText("Computers whose agents you can drive from here.") {
			t.Error("Computers still shows its description")
		}
		rows := tt.FindAll("Studio")
		if len(rows) == 0 {
			t.Fatal("no Studio row")
		}
		r := rows[len(rows)-1]
		// Hover: the row tints, the trash fades in.
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
		e.idle(400 * time.Millisecond)
		for _, d := range []bool{false, true} {
			tt.SetDark(d)
			e.idle(300 * time.Millisecond)
			shot(t, tt, map[bool]string{false: "light-5b-hover", true: "dark-5b-hover"}[d])
		}
		tt.SetDark(false)
		// Rename… from its context menu: the field shows only then.
		if err := tt.RightClick("Studio"); err != nil {
			t.Fatal(err)
		}
		if m := strings.Join(tt.Menu(), "|"); m != "Rename…|-|Forget…" {
			t.Fatalf("row menu %q", m)
		}
		if err := tt.ChooseMenuItem("Rename…"); err != nil {
			t.Fatal(err)
		}
		e.idle(300 * time.Millisecond)
		if active, _ := tt.TextInputActive(); !active || a.hds.hdm.renaming != id {
			t.Fatalf("Rename… gave no field (active %v renaming %q)", active, a.hds.hdm.renaming)
		}
		tt.Key(ui.Super, ui.KeyA)
		tt.Type("Office")
		e.idle(100 * time.Millisecond)
		tt.Key(0, ui.KeyEnter)
		e.wait(t, "renamed", func() bool { return tt.HasText("Office") && len(s.list()) == 1 && s.list()[0].Label == "Office" })
		e.idle(300 * time.Millisecond)
		if a.hds.hdm.renaming != "" || !a.hds.hdm.managing {
			t.Fatalf("after rename: renaming %q managing %v", a.hds.hdm.renaming, a.hds.hdm.managing)
		}
		// A press on the name opens that computer: it is no text field.
		click("Office")
		e.idle(300 * time.Millisecond)
		if active, _ := tt.TextInputActive(); active {
			t.Error("a press on the name focused a text field")
		}
		if a.hds.hdm.managing {
			t.Error("a press on the row left Computers open")
		}
		e.wait(t, "row opened Office", func() bool { return a.hds.reg.State().Selected == id })
		e.idle(600 * time.Millisecond)

		// Forget…: the trash shows on hover, and asks first.
		click("Office")
		e.idle(500 * time.Millisecond)
		click("Manage computers…")
		e.idle(600 * time.Millisecond)
		rows = tt.FindAll("Office")
		r = rows[len(rows)-1]
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
		e.idle(400 * time.Millisecond)
		trash := tt.FindAll("Forget")
		if len(trash) == 0 {
			t.Fatal("no trash on the hovered row")
		}
		tt.ClickAt(trash[0].X+trash[0].W/2, trash[0].Y+trash[0].H/2)
		e.idle(600 * time.Millisecond)
		if !a.hds.hdm.forgetting || a.hds.hdm.forgetHost.ID != id {
			t.Fatalf("the trash did not ask (forgetting %v)", a.hds.hdm.forgetting)
		}
		if !a.hds.hdm.managing {
			t.Error("the trash's press closed Computers (it opened the row too)")
		}
		for _, d := range []bool{false, true} {
			tt.SetDark(d)
			e.idle(300 * time.Millisecond)
			shot(t, tt, map[bool]string{false: "light-6-forget", true: "dark-6-forget"}[d])
		}
		tt.SetDark(false)
		e.idle(300 * time.Millisecond)
		// The alert's button, not the row's icon button with the same tooltip.
		fs := tt.FindAll("Forget")
		if len(fs) == 0 {
			t.Fatal("no Forget button")
		}
		f := fs[len(fs)-1]
		tt.ClickAt(f.X+f.W/2, f.Y+f.H/2)
		e.wait(t, "forgotten", func() bool { return len(s.list()) == 0 })
		e.idle(1500 * time.Millisecond)
		if tt.HasText("Office") {
			shot(t, tt, name("7x-stale"))
			st := a.hds.reg.State()
			t.Fatalf("still shows Office: hosts %+v selected %q", st.Hosts, st.Selected)
		}
		e.idle(600 * time.Millisecond)
		shot(t, tt, name("7-empty"))
		if st, _ := hdmRemote().Status(id); st.State == herdr.TunnelReady {
			t.Errorf("forgotten host's tunnel still open: %+v", st)
		}
		// With the last other computer gone there is nothing to list: the
		// dialog closes, and the chip's menu offers no Manage again.
		if a.hds.hdm.managing {
			t.Error("Computers stayed open with no other computer")
		}
		click("This Mac")
		e.idle(500 * time.Millisecond)
		if tt.HasText("Manage computers…") {
			t.Error("with this computer alone again, the chip's menu offers Manage computers…")
		}
		tt.Key(0, ui.KeyEscape)
		e.idle(500 * time.Millisecond)
	}
}
