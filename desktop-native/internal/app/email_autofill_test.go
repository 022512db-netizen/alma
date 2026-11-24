package app

import (
	"strings"
	"testing"
)

// TestEmailAutofillFollowsTyping: the hosts follow the address while it is
// typed one key at a time, and a host the user changed stays (Discord:
// Melvin — "user@g" froze the host at imap.g).
func TestEmailAutofillFollowsTyping(t *testing.T) {
	f := chNewEmailForm()
	for _, r := range "user@gmail.com" {
		f.email += string(r)
		f.chEmailFill()
	}
	if f.imapHost != "imap.gmail.com" || f.smtpHost != "smtp.gmail.com" || f.username != "user@gmail.com" {
		t.Fatalf("got imap=%q smtp=%q user=%q", f.imapHost, f.smtpHost, f.username)
	}
	f.imapHost = "imap.custom.net"
	f.email = "user@gmail.co"
	f.chEmailFill()
	if f.imapHost != "imap.custom.net" {
		t.Fatalf("user-set host overwritten: %q", f.imapHost)
	}
	if f.smtpHost != "smtp.gmail.co" {
		t.Fatalf("auto host not following: %q", f.smtpHost)
	}
}

func TestEmailHostInError(t *testing.T) {
	f := chNewEmailForm()
	f.imapHost, f.smtpHost = "imap.g", "smtp.g"
	got := chEmailHostMsg("IMAP: EOF; SMTP: getaddrinfo ENOTFOUND", f)
	if !strings.Contains(got, "IMAP imap.g:993: EOF") || !strings.Contains(got, "SMTP smtp.g:465: getaddrinfo") {
		t.Fatalf("got %q", got)
	}
}
