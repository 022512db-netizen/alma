package app

import (
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func TestHdcRewindableAndBranchable(t *testing.T) {
	b := &herdr.ChatBackend{}
	// Remote computers are rewindable and branchable too: ChatBackend proxies /api/herdr/*.
	remoteClaude := &hdcSel{Backend: b, Remote: true, Pane: herdr.ChatPane{Agent: "claude"}}
	if !hdcRewindable(remoteClaude) {
		t.Fatal("remote claude pane should be rewindable")
	}
	if !hdcBranchable(remoteClaude) {
		t.Fatal("remote claude pane should be branchable")
	}
	// agy is rewindable but not file-branchable.
	agy := &hdcSel{Backend: b, Pane: herdr.ChatPane{Agent: "agy"}}
	if !hdcRewindable(agy) {
		t.Fatal("agy should be rewindable")
	}
	if hdcBranchable(agy) {
		t.Fatal("agy should not be branchable")
	}
	// Bare shell is neither.
	shell := &hdcSel{Backend: b, Pane: herdr.ChatPane{Agent: ""}}
	if hdcRewindable(shell) || hdcBranchable(shell) {
		t.Fatal("shell should be neither rewindable nor branchable")
	}
}

func TestUx58EndsAndTurnUsers(t *testing.T) {
	t0 := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	items := []herdr.ChatItem{
		{ID: "u1", Kind: herdr.KindUser, Text: "first", Time: t0},
		{ID: "a1", Kind: herdr.KindAssistant, Text: "checking...", Time: t0.Add(2 * time.Second)},
		{ID: "t1", Kind: herdr.KindTool, Time: t0.Add(5 * time.Second)},
		{ID: "a2", Kind: herdr.KindAssistant, Text: "all done", Time: t0.Add(15 * time.Second)},
		{ID: "u2", Kind: herdr.KindUser, Text: "second", Time: t0.Add(30 * time.Second)},
		{ID: "q1", Kind: herdr.KindUser, Text: "queued", Queued: true, Time: t0.Add(32 * time.Second)},
		{ID: "a3", Kind: herdr.KindAssistant, Text: "reply two", Time: t0.Add(45 * time.Second)},
	}
	ends := ux58Ends(items, false)
	if len(ends) != 2 {
		t.Fatalf("ends = %d, want 2", len(ends))
	}
	if ends["a2"].user == nil || ends["a2"].user.ID != "u1" {
		t.Fatalf("a2 turn user = %+v, want u1", ends["a2"].user)
	}
	if ends["a3"].user == nil || ends["a3"].user.ID != "u2" {
		t.Fatalf("a3 turn user = %+v, want u2", ends["a3"].user)
	}
	tu := ux58TurnUsers(items)
	if tu["a1"] == nil || tu["a1"].ID != "u1" {
		t.Fatalf("intermediate a1 turn user = %+v, want u1", tu["a1"])
	}
	if tu["a2"] == nil || tu["a2"].ID != "u1" {
		t.Fatalf("a2 turn user = %+v, want u1", tu["a2"])
	}
	if tu["a3"] == nil || tu["a3"].ID != "u2" {
		t.Fatalf("a3 turn user = %+v, want u2", tu["a3"])
	}
}

func TestHdcCiteLocateUserMessage(t *testing.T) {
	items := []herdr.ChatItem{
		{ID: "u1", Kind: herdr.KindUser, Text: "Please align the Herdr message card actions"},
		{ID: "a1", Kind: herdr.KindAssistant, Text: "Sure, aligning Copy, Retry and Edit now."},
		{ID: "u2", Kind: herdr.KindUser, Text: "> Please align the Herdr message card actions\n\nAlso add Branch."},
	}
	idx, occ, ok := hdcCiteLocate(items, 2, "Please align the Herdr message card actions", nil)
	if !ok || idx != 0 || occ != 0 {
		t.Fatalf("locate user quote = (%d, %d, %v), want (0, 0, true)", idx, occ, ok)
	}
}
