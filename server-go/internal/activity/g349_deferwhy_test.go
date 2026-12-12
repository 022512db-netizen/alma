package activity

import (
	"errors"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// G349: a suggestions deferral says why, for the Node wake reason.
func TestG349SuggestionsDeferWhy(t *testing.T) {
	f := setupModel(t, "g1:m1")
	f.exec(t, `INSERT INTO providers (id, name, type, api_key, created_at, updated_at) VALUES ('g1', 'G', 'magpie-gw', 'k', 'c', 'u')`)
	f.exec(t, `INSERT INTO activity_sessions (id, started_at, analysis_status, analysis_title, created_at, updated_at)
		VALUES ('s-a', ?, 'analyzed', 'T', 1, 1)`, f.now.UnixMilli()-1000)
	why := func(target string) string {
		t.Helper()
		_, err := routetest.Do(t, f.reg, "GET", target, "")
		if !errors.Is(err, httpx.ErrDefer) {
			t.Fatal(target, err)
		}
		return httpx.DeferWhy(err)
	}
	if w := why("/api/activity-recorder/suggestions"); w != "tool model: provider type magpie-gw" {
		t.Fatal(w)
	}
	if w := why("/api/activity-recorder/suggestions?a[b]=1"); w != "query shape" {
		t.Fatal(w)
	}
	f.svc.Model.Tool = nil
	if w := why("/api/activity-recorder/suggestions?force=1"); w != "no tool model" {
		t.Fatal(w)
	}
}
