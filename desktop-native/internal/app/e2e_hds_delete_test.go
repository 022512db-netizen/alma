//go:build e2e

package app

// Deleting a chat (Discord: flydreamu2, #898): Delete… in a chat's menu asks
// first; "Also delete Claude's session" is off until ticked, and the server
// is asked to delete the pane with the record only when it is.

import (
	"encoding/json"
	"testing"
	"time"
)

func TestE2EHdsDelete(t *testing.T) {
	for _, dark := range []bool{false, true} {
		hdsDeleteCase(t, dark)
	}
}

func hdsDeleteCase(t *testing.T, dark bool) {
	mode := map[bool]string{false: "light", true: "dark"}[dark]
	hdcFakeDeleted.Store("")
	// A host that can archive is new enough to delete (State.CanArchive).
	hdcFakeArchive = `{"settings":{"enabled":true},"chats":[]}`
	t.Cleanup(func() { hdcFakeArchive = "" })
	e := hdcE2ESetup(t, dark)
	tt := e.tt
	tt.Frame()
	e.until(t, "chat row", func() bool { _, ok := tt.Find("review"); return ok })

	ask := func() {
		t.Helper()
		if err := tt.RightClick("review"); err != nil {
			t.Fatal(err)
		}
		e.idle(300 * time.Millisecond)
		if err := tt.Click("Delete…"); err != nil {
			t.Fatalf("no Delete… in the chat's menu: %v; texts: %v", err, tt.Texts())
		}
		e.idle(400 * time.Millisecond)
		e.find(t, "Delete review?")
	}
	sent := func() map[string]any {
		var body map[string]any
		e.until(t, "delete request", func() bool {
			s, _ := hdcFakeDeleted.Load().(string)
			return s != "" && json.Unmarshal([]byte(s), &body) == nil
		})
		hdcFakeDeleted.Store("")
		return body
	}

	ask()
	shot(t, tt, "hds-delete-dialog-"+mode)
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	e.idle(400 * time.Millisecond)
	if _, ok := tt.Find("Delete review?"); ok {
		t.Fatal("the dialog stayed after Cancel")
	}
	if s, _ := hdcFakeDeleted.Load().(string); s != "" {
		t.Fatalf("Cancel deleted: %s", s)
	}

	// Unticked: the chat goes, the session's record stays.
	ask()
	if err := tt.Click("Delete"); err != nil {
		t.Fatal(err)
	}
	if b := sent(); b["pane"] != "p2" || b["session_record"] != false {
		t.Fatalf("delete sent %v, want pane p2 without its record", b)
	}
	e.idle(400 * time.Millisecond)

	// Ticked: the record goes too.
	ask()
	if err := tt.Click("Also delete Claude's session"); err != nil {
		t.Fatalf("no record checkbox: %v; texts: %v", err, tt.Texts())
	}
	e.idle(300 * time.Millisecond)
	shot(t, tt, "hds-delete-ticked-"+mode)
	if err := tt.Click("Delete"); err != nil {
		t.Fatal(err)
	}
	if b := sent(); b["pane"] != "p2" || b["session_record"] != true {
		t.Fatalf("delete sent %v, want pane p2 with its record", b)
	}
}
