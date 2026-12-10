package app

import (
	"slices"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// Memory source → MCP server lists only servers with a memory search
// (Discord: xinmm).
func TestMemMCPServers(t *testing.T) {
	got := memMCPServers([]api.CmpMCPTool{
		{ServerName: "web", Name: "web_search"},
		{ServerName: "magpie", Name: "memory_search"},
		{ServerName: "magpie", Name: "memory_save"},
		{ServerName: "notes", Name: "search_memories"},
		{ServerName: "other", Name: "memory_save"},
	})
	if want := []string{"magpie", "notes"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
