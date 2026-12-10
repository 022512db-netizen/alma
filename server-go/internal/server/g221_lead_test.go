package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/lead"
)

// G221: a lead chat's roster joins its turn's ephemeral context, first.
func TestG221LeadEphemeral(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ALMA_USER_DATA_DIR", dir)
	file := filepath.Join(dir, "leads", "leads.json")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	store := `{"version":2,"leads":{"alma:t":{"ref":"alma:t","goal":"ship the release","active":true,"children":[]},` +
		`"alma:off":{"ref":"alma:off","active":false,"children":[]}},"handoffs":[]}`
	if err := os.WriteFile(file, []byte(store), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Server{leads: lead.New(lead.Options{File: file})}
	roster, ok := s.leads.ContextFor("t")
	if !ok || roster == "" || !leadThread("t") {
		t.Fatalf("lead: %v %q", ok, roster)
	}
	ctx := context.Background()
	if got, _ := s.goEphemeral(ctx, nil, "t", false, "", "the send's note"); got != roster+"\n\nthe send's note" {
		t.Fatalf("with base: %q", got)
	}
	if got, _ := s.goEphemeral(ctx, nil, "t", false, "", ""); got != roster {
		t.Fatalf("alone: %q", got)
	}
	if got, _ := s.goEphemeral(ctx, nil, "off", false, "", "x"); got != "x" || leadThread("off") {
		t.Fatalf("not leading: %q", got)
	}
	if !strings.Contains(roster, "ship the release") {
		t.Fatalf("roster without the goal: %q", roster)
	}
	t.Setenv("ALMA_NODE_IDLE_LEAD", "1")
	if idleLeadEnabled() {
		t.Fatal("kill switch")
	}
}
