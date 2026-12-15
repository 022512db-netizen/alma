package main

import "testing"

func TestGs1Ldflags(t *testing.T) {
	if got := gs1Ldflags("windows", "0.4.2758"); got != "-s -w -X main.buildVersion=0.4.2758" {
		t.Fatalf("windows ldflags = %q", got)
	}
	if got := gs1Ldflags("linux", "0.4.2758"); got != "-s -w -X main.buildVersion=0.4.2758" {
		t.Fatalf("linux ldflags = %q", got)
	}
	if got := gs1Ldflags("darwin", "0.4.2758"); got != "-s -w -X main.buildVersion=0.4.2758 -macos="+macMinimumSystemVersion {
		t.Fatalf("darwin ldflags = %q", got)
	}
	if got := gs1Ldflags("windows", ""); got != "-s -w" {
		t.Fatalf("empty version ldflags = %q", got)
	}
	if got := gs1Ldflags("windows", "0.4.2758 bad"); got != "-s -w" {
		t.Fatalf("whitespace version should not inject ldflags, got %q", got)
	}
}
