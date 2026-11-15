package personal

import (
	"strings"
	"testing"
)

// policy.ts buildTriagePrompt: an email's own address goes in as "To: the
// user (…)", so text the user wrote, quoted in the reply, isn't the sender's.
func TestTriagePromptSelf(t *testing.T) {
	_, p := BuildTriagePrompt(InboundMessage{Source: "email", From: "bob@example.com", Self: "me@example.com", Subject: "Re: x", Text: "hi"}, nil, true)
	want := "Source: email\nFrom: bob@example.com\nTo: the user (me@example.com). Anything me@example.com wrote, quoted below, is the user's own words, not the sender's.\nSubject: Re: x\n\nhi\n\nNo open conversations."
	if p != want {
		t.Fatalf("prompt = %q", p)
	}
	_, p = BuildTriagePrompt(InboundMessage{Source: "imessage", Text: "yo"}, nil, false)
	if want := "Source: imessage\n\n\n\n\nyo\n\nNo open conversations."; p != want {
		t.Fatalf("no from/self = %q", p)
	}
	if strings.Contains(p, "To: the user") {
		t.Fatal("no self, no To line")
	}
}
