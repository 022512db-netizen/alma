//go:build contract

package contract

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
)

// nodeRouteRow is a row of server-go/internal/server/noderoutes.json.
type nodeRouteRow struct {
	Method string `json:"method"`
	Path   string `json:"path"`
	Regexp bool   `json:"regexp,omitempty"`
	Flags  string `json:"flags,omitempty"`
}

const nodeRoutesFile = "../internal/server/noderoutes.json"

var routesMDRow = regexp.MustCompile("^\\| ([A-Z]+) \\| `([^`]+)` \\| ([^|]+) \\|")

// TestCtNodeRouteTable keeps noderoutes.json, the table a lazy Go server
// answers Node's 404s from (G23), a superset of the routes Node registers:
// the rows this Node recorded under ALMA_NODE_ROUTE_TABLE (electron/
// route-table.ts) and every row of ROUTES.md, which also has the routes a
// platform or a setting leaves out of this run. CT_UPDATE_GOLDEN=1 adds
// the missing rows.
func TestCtNodeRouteTable(t *testing.T) {
	// ROUTES.md first: a route Node gained since it was written is in
	// neither table, so a lazy Go server answered it 404 (herdr sleep and
	// wake, link-drops, live translate went unseen for days).
	if out, err := exec.Command("sh", "../scripts/routes.sh", "--check").CombinedOutput(); err != nil {
		t.Fatalf("ROUTES.md is stale (sh server-go/scripts/routes.sh, then CT_UPDATE_GOLDEN=1 for noderoutes.json): %v\n%s", err, lastLines(string(out), 20))
	}
	want := map[nodeRouteRow]bool{}
	md, err := os.ReadFile("ROUTES.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(string(md), "\n") {
		m := routesMDRow.FindStringSubmatch(l)
		// The Team host is another server; the catch-all is what the table
		// leaves out.
		if m == nil || strings.TrimSpace(m[3]) == "team-host" || strings.TrimSpace(m[3]) == "catch-all" {
			continue
		}
		want[nodeRouteRow{Method: m[1], Path: m[2]}] = true
	}
	if len(want) < 500 {
		t.Fatalf("ROUTES.md: only %d rows read", len(want))
	}
	if f := os.Getenv("ALMA_NODE_ROUTE_TABLE"); f == "" {
		t.Log("no ALMA_NODE_ROUTE_TABLE: ROUTES.md rows only")
	} else if os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_SERVER") == "go" {
		t.Log("lazy Node: ROUTES.md rows only")
	} else {
		var raw []byte
		for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(200 * time.Millisecond) {
			if raw, err = os.ReadFile(f); err == nil && len(raw) > 0 || time.Now().After(deadline) {
				break
			}
		}
		if err != nil {
			t.Fatalf("Node's route table: %v", err)
		}
		var rows []nodeRouteRow
		if err := json.Unmarshal(raw, &rows); err != nil {
			t.Fatalf("Node's route table: %v", err)
		}
		if len(rows) < 500 {
			t.Fatalf("Node recorded only %d routes", len(rows))
		}
		for _, r := range rows {
			// The Go bridge's calls into Node (a Go server's child only)
			// are not paths a client reaches.
			if !strings.HasPrefix(r.Path, "/__alma_go/") {
				want[r] = true
			}
		}
	}
	var have []nodeRouteRow
	if raw, err := os.ReadFile(nodeRoutesFile); err == nil {
		if err := json.Unmarshal(raw, &have); err != nil {
			t.Fatalf("%s: %v", nodeRoutesFile, err)
		}
	}
	missing := []nodeRouteRow{}
	for r := range want {
		found := false
		for _, h := range have {
			if h == r {
				found = true
				break
			}
		}
		if !found {
			missing = append(missing, r)
		}
	}
	if len(missing) == 0 {
		return
	}
	if os.Getenv("CT_UPDATE_GOLDEN") != "1" {
		t.Fatalf("%s lacks %d of Node's routes (CT_UPDATE_GOLDEN=1 adds them): %v", filepath.Base(nodeRoutesFile), len(missing), missing)
	}
	all := append(have, missing...)
	sort.Slice(all, func(i, j int) bool {
		if all[i].Path != all[j].Path {
			return all[i].Path < all[j].Path
		}
		return all[i].Method < all[j].Method
	})
	var b strings.Builder
	b.WriteString("[\n")
	for i, r := range all {
		line, _ := json.Marshal(r)
		b.Write(line)
		if i < len(all)-1 {
			b.WriteString(",")
		}
		b.WriteString("\n")
	}
	b.WriteString("]\n")
	if err := os.WriteFile(nodeRoutesFile, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("%s: %d rows added", nodeRoutesFile, len(missing))
}

// lastLines is the last n lines of s.
func lastLines(s string, n int) string {
	l := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(l) > n {
		l = l[len(l)-n:]
	}
	return strings.Join(l, "\n")
}
