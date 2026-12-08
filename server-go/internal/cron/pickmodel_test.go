package cron

import (
	"context"
	"testing"
)

// A run neither the job nor chat.defaultModel names takes PickModel's model
// (Discord: humorce); none, or "", is still "No model configured".
func TestPickModelFallback(t *testing.T) {
	s := &Service{}
	if m := s.pickModel(); m != nil {
		t.Fatalf("no PickModel gave %v", m)
	}
	s.PickModel = func(context.Context) string { return "" }
	if m := s.pickModel(); m != nil {
		t.Fatalf(`"" gave %v`, m)
	}
	s.PickModel = func(context.Context) string { return "openrouter:x" }
	if m := s.pickModel(); m != "openrouter:x" {
		t.Fatalf("gave %v", m)
	}
}
