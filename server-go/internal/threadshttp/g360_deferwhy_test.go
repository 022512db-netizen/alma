package threadshttp

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// TestG360DeferWhy: a thread read Go hands back names its rule in the
// Node wake reason (httpx.DeferWhy), a fixed phrase and no thread data.
func TestG360DeferWhy(t *testing.T) {
	const ts = "2026-01-01T00:00:00.000Z"
	lone := `\` + "ud800"
	for msg, want := range map[string]string{
		`{"parts":[null,"tool-Write"]}`: "null tool part",
		`{"parts":{"a":"tool-Edit"}}`:   "tool parts not an array",
		`{"parts":[{"type":"tool-Write","state":"done","input":{"file_path":"/f","content":5}}]}`:                       "write input not strings",
		`{"parts":[{"type":"tool-Edit","state":"done","input":{"file_path":"/f","old_string":null,"new_string":"x"}}]}`: "edit input not strings",
		`{"parts":[{"type":"tool-Write","state":"done","input":{"file_path":"/f","content":"` + lone + `"}}]}`:          "surrogate escape in tool parts",
	} {
		db, reg := setupB8(t)
		thread(t, db, "t", "t", `{}`)
		toolMsg(t, db, "m", "t", ts, msg)
		_, err := routetest.Do(t, reg, "GET", "/api/threads/t/file-writes", "")
		if got := httpx.DeferWhy(err); got != want {
			t.Fatalf("%s: why %q (%v), want %q", msg, got, err, want)
		}
	}
	if got := httpx.DeferWhy(deferWhy("path not rebuilt")); got != "path not rebuilt" {
		t.Fatal(got)
	}
}
