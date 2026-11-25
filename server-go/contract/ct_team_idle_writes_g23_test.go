//go:build contract

package contract

import (
	"os"
	"strconv"
	"strings"
	"testing"
)

// TestCtTeamIdleWritesG23 pins the team writes that, on a server hosting no
// team and a member of none, throw before they touch any state: the
// policy's organizer check (ahead of its own 400s), the invite and archive
// "Enable hosting first", a draft's and a submission's "Not a member of any
// team" (files without a url to inline included), and clearing the draft.
// In lazy go mode they wake no Node; a submission whose files carry a url
// (the gallery read comes first in Node) is Node's, checked after.
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestCtTeamIdleWritesG23 sh scripts/contract.sh node
func TestCtTeamIdleWritesG23(t *testing.T) {
	c := newClient(t)
	ctRequireTeamNone(t, c)
	wakes := func() int {
		b, _ := os.ReadFile(os.Getenv("ALMA_CT_SERVER_LOG"))
		return strings.Count(string(b), "[GoLazy] wake")
	}
	woke := wakes()
	var lines []string
	add := func(name string, r *ctResp) {
		lines = append(lines, name+": "+strconv.Itoa(r.Status)+" "+strings.TrimSpace(string(r.Body)))
	}
	add("policy", c.put("/api/team/policy", map[string]any{"mode": "open"}))
	add("policy bad mode", c.put("/api/team/policy", map[string]any{"mode": "bogus", "topics": 3}))
	add("policy no body", c.put("/api/team/policy", nil))
	add("invite", c.post("/api/team/host/invites", map[string]any{"name": "  Ann  "}))
	add("invite no body", c.post("/api/team/host/invites", nil))
	add("archive", c.put("/api/team/host/channels/ch-1/archived", map[string]any{"archived": true}))
	add("archive bad", c.put("/api/team/host/channels/ch-1/archived", map[string]any{"archived": "yes"}))
	add("draft", c.post("/api/team/drafts", map[string]any{"threadId": "t-1", "text": "hello"}))
	add("draft empty text", c.post("/api/team/drafts", map[string]any{"threadId": "t-1"}))
	add("draft no thread", c.post("/api/team/drafts", map[string]any{"text": "hello"}))
	add("draft clear", c.del("/api/team/drafts"))
	add("draft read", c.get("/api/team/drafts"))
	add("submit", c.post("/api/team/channels/ch-1/submit", map[string]any{"text": "hi", "askTeamAlma": true}))
	add("submit no body", c.post("/api/team/channels/ch-1/submit", nil))
	add("submit files", c.post("/api/team/channels/ch-1/submit", map[string]any{"text": "hi", "files": []any{}}))
	add("submit odd files", c.post("/api/team/channels/ch-1/submit", map[string]any{"files": []any{1, "a", nil, map[string]any{"url": 5}, []any{"x"}}}))
	add("submit files object", c.post("/api/team/channels/ch-1/submit", map[string]any{"files": map[string]any{"url": "x"}}))
	if os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_SERVER") == "go" {
		if w := wakes(); w != woke {
			t.Errorf("lazy: %d Node wake(s) for the idle writes", w-woke)
		}
	}
	add("submit url file", c.post("/api/team/channels/ch-1/submit", map[string]any{"files": []any{map[string]any{"url": "https://example.invalid/a.png"}}}))
	ctRequireTeamNone(t, c)
	goldenCompare(t, "team-idle-writes-g23.golden", lines)
}
