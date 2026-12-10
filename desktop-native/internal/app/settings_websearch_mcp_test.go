package app

import (
	"reflect"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// The MCP server engine lists only servers with a web search tool, as
// mcpWeb.ts's pickSearchTool chooses one (Discord: xinmm).
func TestWsSearchServers(t *testing.T) {
	got := wsSearchServers([]api.CmpMCPTool{
		{ServerName: "magpie", Name: "memory_search"},
		{ServerName: "magpie", Name: "web_search"},
		{ServerName: "magpie", Name: "web_fetch"},
		{ServerName: "notes", Name: "search_memories"},
		{ServerName: "brave", Name: "search"},
		{ServerName: "fs", Name: "read_file"},
	})
	if want := []string{"brave", "magpie"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("wsSearchServers = %v, want %v", got, want)
	}
}
