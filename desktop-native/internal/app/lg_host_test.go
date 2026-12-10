package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// With another computer's agents on show, Legion is that computer's:
// its own squads and operations, read from its server, not this
// computer's (Discord: jym: the page opened empty there).
func TestLegionFollowsTheComputerShown(t *testing.T) {
	a := New()
	a.client = api.NewClient("http://127.0.0.1:1")
	a.cvEnter(lgRoute)

	a.lgUseHost(herdr.LocalHostID)
	local := a.lg()
	if local.host != "" || a.lgClient() != a.client {
		t.Fatalf("this computer's Legion: host %q", local.host)
	}
	local.squadID = "here"
	a.lgb().ops["op:x"] = &lgOpEntry{}

	a.lgUseHost("mac-mini")
	far := a.lg()
	if far == local || far.host != "mac-mini" || far.squadID != "" {
		t.Fatalf("another computer's Legion shares this one's state: %+v", far)
	}
	if a.lgb().ops["op:x"] != nil {
		t.Fatal("another computer's operations share this one's")
	}
	if a.lgClient() == a.client {
		t.Fatal("another computer's Legion read from this computer's server")
	}

	// An Alma chat is its own computer's, whatever the herdr side showed.
	a.cv.page = ""
	if a.lg() != local {
		t.Fatal("off the herdr side, Legion is not this computer's")
	}
	a.cv.page = lgRoute
	if a.lg() != far {
		t.Fatal("back on the page, the computer shown was lost")
	}
}
