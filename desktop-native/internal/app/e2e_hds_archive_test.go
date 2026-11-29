//go:build e2e

package app

// Archived chats: a chat's menu offers Archive, the row under the chats
// counts the archived ones, and the list opens with Reopen and Remove.

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestE2EHdsArchive(t *testing.T) {
	for _, dark := range []bool{false, true} {
		hdsArchiveCase(t, dark)
	}
}

func hdsArchiveCase(t *testing.T, dark bool) {
	now := time.Now().UnixMilli()
	hdcFakeArchive = fmt.Sprintf(`{"settings":{"enabled":true,"max_tabs":6,"idle_hours":3,"sleep_enabled":true},"chats":[
		{"id":"a","archived_at":%d,"reason":"auto","workspace":"alma","title":"Fix the login redirect loop","agent":"claude","session":"s7"},
		{"id":"b","archived_at":%d,"reason":"auto","workspace":"alma","tab":"release notes","agent":"codex","session":"s8"},
		{"id":"c","archived_at":%d,"reason":"manual","workspace":"site","title":"Pricing page copy","agent":"claude","session":"s9"}]}`,
		now-40*60_000, now-5*3_600_000, now-3*86_400_000)
	t.Cleanup(func() { hdcFakeArchive = "" })
	e := hdcE2ESetup(t, dark)
	tt := e.tt
	tt.Frame()
	e.until(t, "archived row", func() bool { _, ok := tt.Find("Archived chats"); return ok })
	mode := map[bool]string{false: "light", true: "dark"}[dark]
	shot(t, tt, "hds-archive-row-"+mode)

	if err := tt.RightClick("review"); err != nil {
		t.Fatal(err)
	}
	e.idle(300 * time.Millisecond)
	if _, ok := tt.Find("Archive"); !ok {
		t.Fatalf("no Archive on an idle claude chat; texts: %v", tt.Texts())
	}
	shot(t, tt, "hds-archive-menu-"+mode)
	tt.Key(0, ui.KeyEscape)
	e.idle(300 * time.Millisecond)

	if err := tt.Click("Archived chats"); err != nil {
		t.Fatal(err)
	}
	e.until(t, "archived list", func() bool { _, ok := tt.Find("Pricing page copy"); return ok })
	for _, s := range []string{"Fix the login redirect loop", "release notes"} {
		e.find(t, s)
	}
	// Alma never archives by itself (postmortem/356): no switch, no
	// tab limit, no idle hours, even when the server still sends them.
	for _, s := range []string{"Archive idle chats automatically", "Advanced", "Tabs kept per workspace", "Hours idle before archiving"} {
		if _, ok := tt.Find(s); ok {
			t.Fatalf("%q still in the archived list: %v", s, tt.Texts())
		}
	}
	shot(t, tt, "hds-archive-dialog-"+mode)
}
