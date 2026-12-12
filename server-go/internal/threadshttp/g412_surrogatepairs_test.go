package threadshttp

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// G412: file-writes and diff-stats answer in Go for a tool part holding a
// well-formed surrogate pair or an escaped backslash before "ud"; only a
// lone surrogate escape still defers.
func TestG412SurrogatePairsInGo(t *testing.T) {
	const ts = "2026-01-01T00:00:00.000Z"
	bs := `\`
	for content, want := range map[string]string{
		bs + "ud83d" + bs + "ude00 ok":           "",
		`C:` + bs + bs + `udata` + bs + bs + `x`: "",
		`re = /` + bs + bs + `uD83C/`:            "",
		bs + "ud83d alone":                       "surrogate escape in tool parts",
		"tail " + bs + "ude00":                   "surrogate escape in tool parts",
	} {
		for _, route := range []string{"file-writes", "diff-stats"} {
			db, reg := setupB8(t)
			thread(t, db, "t", "t", `{}`)
			toolMsg(t, db, "m", "t", ts, `{"parts":[{"type":"tool-Write","state":"output-available","input":{"file_path":"/f","content":"`+content+`"}}]}`)
			_, err := routetest.Do(t, reg, "GET", "/api/threads/t/"+route, "")
			if got := httpx.DeferWhy(err); got != want || (want == "" && err != nil) {
				t.Errorf("%s %q: why %q (%v), want %q", route, content, got, err, want)
			}
		}
	}
}
