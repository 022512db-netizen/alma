//go:build contract

package contract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// B77: GET and PUT /api/herdr/mutes, now Go's, and the file they keep
// (<userData>/herdr/muted-workspaces.json). Ids start with "b77-" so the
// lists other tests leave behind are filtered out. Node, Go, go-proxy and
// TURNS share one golden.
func TestCtHerdrMutesB77(t *testing.T) {
	c := newClient(t)
	data := os.Getenv("ALMA_CT_DATA")
	ids := []string{"b77-w2", "b77-w1", "b77-😀", "b77-～", "b77-t1", "b77-t0"}
	t.Cleanup(func() {
		for _, id := range ids {
			c.put("/api/herdr/mutes", map[string]any{"workspace": id, "muted": false})
			c.put("/api/herdr/mutes", map[string]any{"tab": id, "muted": false})
		}
	})
	mine := func(raw []byte) string {
		var o map[string][]string
		if err := json.Unmarshal(raw, &o); err != nil {
			return "unparsed " + string(raw)
		}
		keep := func(ss []string) []string {
			out := []string{}
			for _, s := range ss {
				if strings.HasPrefix(s, "b77-") {
					out = append(out, s)
				}
			}
			return out
		}
		b, _ := json.Marshal(map[string][]string{"workspaces": keep(o["workspaces"]), "tabs": keep(o["tabs"])})
		return string(b)
	}
	var lines []string
	step := func(label string, res *ctResp) {
		t.Helper()
		body := string(res.Body)
		if res.Status == 200 {
			body = mine(res.Body)
		}
		l := label + " -> " + itoa(res.Status) + " " + body
		if data != "" {
			if b, err := os.ReadFile(filepath.Join(data, "herdr", "muted-workspaces.json")); err == nil {
				l += " | file " + mine(b)
			} else {
				l += " | no file"
			}
		}
		lines = append(lines, l)
	}
	step("get", c.get("/api/herdr/mutes"))
	step("ws w2", c.put("/api/herdr/mutes", map[string]any{"workspace": "b77-w2"}))
	step("ws w1 muted", c.put("/api/herdr/mutes", map[string]any{"workspace": "b77-w1", "muted": true}))
	step("ws emoji", c.put("/api/herdr/mutes", map[string]any{"workspace": "b77-😀"}))
	step("ws fullwidth", c.put("/api/herdr/mutes", map[string]any{"workspace": "b77-～", "muted": "no"}))
	step("tab wins", c.put("/api/herdr/mutes", map[string]any{"workspace": "b77-other", "tab": "b77-t1"}))
	step("tab t0", c.put("/api/herdr/mutes", map[string]any{"tab": "b77-t0", "muted": nil}))
	step("unmute 0", c.put("/api/herdr/mutes", map[string]any{"workspace": "b77-w2", "muted": 0}))
	step("unmute false", c.put("/api/herdr/mutes", map[string]any{"workspace": "b77-w2", "muted": false}))
	step("unmute tab", c.put("/api/herdr/mutes", map[string]any{"tab": "b77-t1", "muted": false}))
	step("unmute missing", c.put("/api/herdr/mutes", map[string]any{"tab": "b77-none", "muted": false}))
	step("empty tab falls to ws", c.put("/api/herdr/mutes", map[string]any{"tab": "", "workspace": "b77-w2"}))
	step("bad none", c.put("/api/herdr/mutes", map[string]any{}))
	step("bad number", c.put("/api/herdr/mutes", map[string]any{"tab": 3, "workspace": false}))
	step("bad no body", c.put("/api/herdr/mutes", nil))
	step("get", c.get("/api/herdr/mutes"))
	goldenCompare(t, "herdr_mutes_b77.golden", lines)
}
