package app

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Cmd+S puts the message aside and empties the box; on an empty box it
// brings back the only entry, or opens the list when there are several.
func TestStashKey(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	a := New()
	a.stash = stashState{loaded: true}
	now := time.Unix(1_800_000_000, 0)

	text := "  half a thought  "
	if !a.stashKey(&text, now) || text != "" {
		t.Fatalf("stash: text = %q", text)
	}
	if len(a.stash.entries) != 1 || a.stash.entries[0].Text != "half a thought" {
		t.Fatalf("entries = %+v", a.stash.entries)
	}
	// Empty box, one entry: it comes straight back.
	if !a.stashKey(&text, now) || text != "half a thought" || len(a.stash.entries) != 0 {
		t.Fatalf("restore one: text = %q, entries = %d", text, len(a.stash.entries))
	}

	text = "first"
	a.stashKey(&text, now)
	text = "second"
	a.stashKey(&text, now.Add(time.Second))
	if a.stash.entries[0].Text != "second" {
		t.Fatal("the newest entry is not first")
	}
	// Empty box, two entries: the list opens, nothing changes.
	if a.stashKey(&text, now) || !a.stash.open || len(a.stash.entries) != 2 {
		t.Fatalf("two entries: open = %v", a.stash.open)
	}
	// Restoring into a box that holds text appends after a blank line.
	got, ok := a.stashTake(a.stash.entries[1].ID, "now this\n")
	if !ok || got != "now this\n\nfirst" || a.stash.open {
		t.Fatalf("take = %q %v open=%v", got, ok, a.stash.open)
	}

	// Kept across restarts.
	b := New()
	b.stashLoad()
	if len(b.stash.entries) != 1 || b.stash.entries[0].Text != "second" {
		t.Fatalf("reloaded = %+v", b.stash.entries)
	}
	b.stashDelete(b.stash.entries[0].ID)
	if len(b.stash.entries) != 0 {
		t.Fatal("delete kept the entry")
	}

	// At most stashMax, oldest dropped.
	for i := 0; i < stashMax+3; i++ {
		s := strings.Repeat("x", i+1)
		b.stashKey(&s, now)
	}
	if len(b.stash.entries) != stashMax || b.stash.entries[0].Text != strings.Repeat("x", stashMax+3) {
		t.Fatalf("cap: %d entries", len(b.stash.entries))
	}
}

func TestStashSnippet(t *testing.T) {
	if got := stashSnippetOf("a\n\n  b\tc"); got != "a b c" {
		t.Fatalf("%q", got)
	}
	if got := stashSnippetOf(strings.Repeat("字", 100)); len([]rune(got)) != stashSnippet+1 {
		t.Fatalf("%d runes", len([]rune(got)))
	}
}

// A stashed or queued message shows a reference by its name, not its link.
func TestStashQueueMentionByName(t *testing.T) {
	s := "see @[Fix the login](alma://thread/t9) and @[note](alma://thread/t1/message/m2) please"
	if got := stashSnippetOf(s); got != "see @Fix the login and @note please" {
		t.Fatalf("stash %q", got)
	}
	if got := ux25QueueLabel(&cmpQueued{content: s}); got != "see @Fix the login and @note please" {
		t.Fatalf("queue %q", got)
	}
}
