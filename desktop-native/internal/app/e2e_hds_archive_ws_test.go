//go:build e2e

package app

import (
	"fmt"
	"testing"
	"time"
)

// TestE2EHdsArchiveByWorkspace: the archived chats are each workspace's.
// With every workspace showing, the list puts each chat under its
// workspace; with one picked, the row under its chats counts only that
// workspace's, and the list shows only them.
func TestE2EHdsArchiveByWorkspace(t *testing.T) {
	now := time.Now().UnixMilli()
	hdcFakeArchive = fmt.Sprintf(`{"settings":{"enabled":true,"max_tabs":6,"idle_hours":3},"chats":[
		{"id":"a","archived_at":%d,"reason":"auto","workspace_id":"w1","workspace":"alma","title":"Fix the login redirect loop","agent":"claude","session":"s7"},
		{"id":"c","archived_at":%d,"reason":"manual","workspace_id":"w9","workspace":"site","title":"Pricing page copy","agent":"claude","session":"s9"},
		{"id":"b","archived_at":%d,"reason":"auto","workspace_id":"w1","workspace":"alma","tab":"release notes","agent":"codex","session":"s8"}]}`,
		now-40*60_000, now-2*3_600_000, now-5*3_600_000)
	t.Cleanup(func() { hdcFakeArchive = "" })
	for _, dark := range []bool{false, true} {
		mode := map[bool]string{false: "light", true: "dark"}[dark]
		e := hdcE2ESetup(t, dark)
		tt := e.tt
		e.a.hdsSetProject("local", "")
		e.until(t, "archived row", func() bool { _, ok := tt.Find("Archived chats"); return ok })
		if err := tt.Click("Archived chats"); err != nil {
			t.Fatal(err)
		}
		e.until(t, "archived list", func() bool { _, ok := tt.Find("Pricing page copy"); return ok })
		e.idle(400 * time.Millisecond)
		shot(t, tt, "hds-archive-ws-all-"+mode)
		site, alma := e.find(t, "site"), e.find(t, "release notes")
		if pr := e.find(t, "Pricing page copy"); !(pr.Y > site.Y && pr.Y > alma.Y) {
			t.Errorf("site's chat isn't under its heading after alma's: site %v, alma's last %v, pricing %v", site, alma, pr)
		}
		if err := tt.Click("Close"); err != nil {
			t.Fatal(err)
		}
		e.idle(400 * time.Millisecond)

		e.a.hdsSetProject("local", "w1")
		tt.Frame()
		e.idle(400 * time.Millisecond)
		if _, ok := tt.Find("2"); !ok {
			t.Errorf("the row doesn't count alma's 2; texts: %v", tt.Texts())
		}
		shot(t, tt, "hds-archive-ws-row-"+mode)
		if err := tt.Click("Archived chats"); err != nil {
			t.Fatal(err)
		}
		e.until(t, "alma's list", func() bool { _, ok := tt.Find("release notes"); return ok })
		e.idle(400 * time.Millisecond)
		shot(t, tt, "hds-archive-ws-one-"+mode)
		if _, ok := tt.Find("Pricing page copy"); ok {
			t.Errorf("site's chat shows in alma's list")
		}
		e.a.hdsSetProject("local", "")
		e.a.Close()
	}
}
