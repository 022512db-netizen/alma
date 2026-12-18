package app

import (
	"encoding/json"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// Mirrors server-go/internal/server/lead_mute_test.go: lead-main leads
// kid2 (Alma) and the herdr pane p-mid, which leads p-grand in turn;
// kid1 is a child only by its metadata.leadParentId.
func leadMuteApp(t *testing.T) *App {
	t.Helper()
	a := &App{
		unread:       map[string]bool{},
		generating:   map[string]bool{},
		settingsTree: map[string]any{},
		threads: []api.Thread{
			{ID: "lead-main", Title: "Lead Main"},
			{ID: "kid1", Title: "Subtask 1", Metadata: json.RawMessage(`{"leadParentId":"lead-main"}`)},
			{ID: "kid2", Title: "Subtask 2"},
			{ID: "solo", Title: "Solo"},
		},
		threadsReady: true,
	}
	h := a.leadHub()
	h.all["alma:lead-main"] = api.LeadSummary{Ref: "alma:lead-main", Children: []string{"alma:kid2", "herdr:p-mid", "alma:lead-main"}}
	h.all["herdr:p-mid"] = api.LeadSummary{Ref: "herdr:p-mid"}
	h.refs["herdr:p-mid"] = &leadRef{ref: "herdr:p-mid", links: &api.LeadLinks{Children: []api.LeadChild{{Ref: "herdr:p-grand", Archived: true}}}}
	h.allVer++
	return a
}

func TestLeadChildNotificationMute(t *testing.T) {
	a := leadMuteApp(t)
	local := herdr.LocalHostID
	check := func(step string, got, want bool) {
		t.Helper()
		if got != want {
			t.Errorf("%s: muted = %v, want %v", step, got, want)
		}
	}
	// Unset: children's finished rounds are muted, the lead is not.
	check("lead finished", a.leadMutesThread("lead-main", false), false)
	check("solo finished", a.leadMutesThread("solo", false), false)
	check("metadata child finished", a.leadMutesThread("kid1", false), true)
	check("lead hub child finished", a.leadMutesThread("kid2", false), true)
	check("herdr child finished", a.leadMutesHerdr(local, "p-mid", false), true)
	check("herdr grandchild finished", a.leadMutesHerdr(local, "p-grand", false), true)
	check("other herdr pane", a.leadMutesHerdr(local, "p-other", false), false)
	// A child that needs the user still notifies.
	check("child approval", a.leadMutesThread("kid2", true), false)
	check("herdr grandchild blocked", a.leadMutesHerdr(local, "p-grand", true), false)

	// Needs-you off: those are muted too; the lead's still go out.
	a.settingsTree = map[string]any{"ui": map[string]any{"notifyLeadChildNeedsYou": false}}
	check("child approval, needs-you off", a.leadMutesThread("kid2", true), true)
	check("herdr grandchild blocked, needs-you off", a.leadMutesHerdr(local, "p-grand", true), true)
	check("lead approval, needs-you off", a.leadMutesThread("lead-main", true), false)

	// Off: every child notifies again.
	a.settingsTree = map[string]any{"ui": map[string]any{"muteLeadChildNotifications": false, "notifyLeadChildNeedsYou": false}}
	check("child finished, off", a.leadMutesThread("kid1", false), false)
	check("herdr grandchild finished, off", a.leadMutesHerdr(local, "p-grand", false), false)
}

func TestLeadChildNotifyMutedMatrix(t *testing.T) {
	for _, c := range []struct{ mute, keep, child, needsYou, want bool }{
		{true, true, false, false, false},
		{true, true, true, false, true},
		{true, true, true, true, false},
		{true, false, true, true, true},
		{false, false, true, false, false},
	} {
		if got := leadChildNotifyMuted(c.mute, c.keep, c.child, c.needsYou); got != c.want {
			t.Errorf("%+v: got %v", c, got)
		}
	}
	if settingsDefaults[leadMutePath] != true || settingsDefaults[leadNeedsYouPath] != true {
		t.Fatal("both Lead child notification settings default on")
	}
}
