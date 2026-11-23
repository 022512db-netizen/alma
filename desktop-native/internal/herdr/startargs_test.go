package herdr

import (
	"slices"
	"testing"
)

func TestStartArgsFollowSkipPermissions(t *testing.T) {
	defer SetSkipPermissions(false)
	if a := StartArgs("claude"); a != nil {
		t.Fatalf("off: %v", a)
	}
	SetSkipPermissions(true)
	if a := StartArgs("claude"); !slices.Equal(a, []string{"--dangerously-skip-permissions"}) {
		t.Fatalf("claude: %v", a)
	}
	if a := StartArgs("codex"); !slices.Equal(a, []string{"--dangerously-bypass-approvals-and-sandbox"}) {
		t.Fatalf("codex: %v", a)
	}
	if a := StartArgs("pi"); a != nil {
		t.Fatalf("pi: %v", a)
	}
}
