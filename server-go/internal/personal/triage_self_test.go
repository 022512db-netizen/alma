package personal

import (
	"strings"
	"testing"
)

// policy.ts buildTriagePrompt: an email's own address goes in as "To: the
// user (…)", so text the user wrote, quoted in the reply, isn't the sender's.
func TestTriagePromptSelf(t *testing.T) {
	_, p := BuildTriagePrompt(InboundMessage{Source: "email", From: "bob@example.com", Self: "me@example.com", Subject: "Re: x", Text: "hi"}, nil, true, "", nil)
	want := "Source: email\nFrom: bob@example.com\nTo: the user (me@example.com). Anything me@example.com wrote, quoted below, is the user's own words, not the sender's.\nSubject: Re: x\n\nhi\n\nNo open conversations."
	if p != want {
		t.Fatalf("prompt = %q", p)
	}
	_, p = BuildTriagePrompt(InboundMessage{Source: "imessage", Text: "yo"}, nil, false, "", nil)
	if want := "Source: imessage\n\n\n\n\nyo\n\nNo open conversations."; p != want {
		t.Fatalf("no from/self = %q", p)
	}
	if strings.Contains(p, "To: the user") {
		t.Fatal("no self, no To line")
	}
}

// Triage reads the user's USER.md: what matters to them outranks the rules
// for everyone (Discord: Aice).
func TestTriagePromptReadsUserProfile(t *testing.T) {
	sys, p := BuildTriagePrompt(InboundMessage{Source: "email", From: "bank@example.com", Text: "Your statement is ready"}, nil, true, "  Statements from my bank matter; never ignore them.\n", nil)
	if !strings.Contains(p, "About the user (USER.md):\nStatements from my bank matter; never ignore them.") {
		t.Fatalf("prompt lacks USER.md:\n%s", p)
	}
	if !strings.Contains(sys, "outranks these defaults") || !strings.Contains(sys, "is notify, not ignore") {
		t.Fatalf("system lacks the profile rule:\n%s", sys)
	}
	sys, p = BuildTriagePrompt(InboundMessage{Source: "email", Text: "hi"}, nil, true, " \n", nil)
	if strings.Contains(p, "USER.md") || strings.Contains(sys, "USER.md") {
		t.Fatal("an empty USER.md still shows")
	}
}

// Triage reads what memory holds about the message (Discord: Aice).
func TestTriagePromptReadsMemories(t *testing.T) {
	m := InboundMessage{Source: "email", From: "Lee <lee@school.example>", Subject: "Field trip", Text: "Sign the form by Friday"}
	if q := TriageMemoryQuery(m); q != "Lee <lee@school.example>\nField trip\nSign the form by Friday" {
		t.Fatalf("query = %q", q)
	}
	sys, p := BuildTriagePrompt(m, nil, true, "", []string{"  My daughter goes to the school Lee teaches at. ", " "})
	if !strings.Contains(p, "What Alma remembers about the user:\n- My daughter goes to the school Lee teaches at.") {
		t.Fatalf("prompt lacks memories:\n%s", p)
	}
	if !strings.Contains(sys, "What Alma remembers about the user") {
		t.Fatalf("system lacks the memory rule:\n%s", sys)
	}
	sys, p = BuildTriagePrompt(m, nil, true, "", []string{" "})
	if strings.Contains(p+sys, "remembers") {
		t.Fatal("blank memories still show")
	}
}
