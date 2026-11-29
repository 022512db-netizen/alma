package app

import (
	"path/filepath"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// starryard: a nickname for someone else shows in place of their name,
// on their messages too, and survives a restart; clearing it brings the
// name back.
func TestTeamNicknames(t *testing.T) {
	p := filepath.Join(t.TempDir(), "nicks.json")
	old := teamNicksPath
	teamNicksPath = func() string { return p }
	teamNicks, teamNicksLoaded = nil, false
	t.Cleanup(func() { teamNicksPath = old; teamNicks, teamNicksLoaded = nil, false })

	m := &api.CVTeamMessage{Role: "user", Metadata: api.CVTeamMeta{TeamAuthor: &api.CVTeamAuthor{MemberID: "m1", Name: "Bob"}}}
	if got := cvTeamAuthorOf(m); got != "Bob" {
		t.Fatalf("author %q, want Bob", got)
	}
	teamSetNick("m1", "  Bobby ")
	teamNicks, teamNicksLoaded = nil, false // a restart reads the file
	if got := cvTeamAuthorOf(m); got != "Bobby" {
		t.Fatalf("author %q, want Bobby", got)
	}
	if got := teamShownName("m2", "Ann"); got != "Ann" {
		t.Fatalf("shown %q, want Ann", got)
	}
	teamSetNick("m1", "")
	if got := teamShownName("m1", "Bob"); got != "Bob" {
		t.Fatalf("cleared shown %q, want Bob", got)
	}
}
