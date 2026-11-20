package app

import "testing"

// A project made, changed or removed from elsewhere — `alma project create`
// in a conversation — reaches the sidebar without a restart.
func TestSbWorkspaceEvent(t *testing.T) {
	for _, ty := range []string{"workspace_created", "workspace_updated", "workspace_deleted"} {
		if !sbWorkspaceEvent(ty) {
			t.Errorf("%s: no refetch", ty)
		}
	}
	if sbWorkspaceEvent("thread_updated") {
		t.Error("thread_updated refetched the projects")
	}
}
