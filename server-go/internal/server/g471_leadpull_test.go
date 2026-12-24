package server

import (
	"context"
	"testing"

	"github.com/yetone/alma/server-go/internal/herdr"
	"github.com/yetone/alma/server-go/internal/lead"
)

var _ lead.PullHost = (*leadHost)(nil)

// Failing CI goes back to its thread unless Settings → Git says no.
func TestG471LeadFixCI(t *testing.T) {
	s := newG159Server(t)
	h := &leadHost{s: s}
	ctx := context.Background()
	db := h.db()
	if _, err := db.Exec(`DROP TABLE IF EXISTS app_settings; CREATE TABLE app_settings (id TEXT PRIMARY KEY, settings_data TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if !h.FixCI(ctx) {
		t.Fatal("off without settings")
	}
	if leadFixCI(ctx, nil) {
		t.Fatal("on without a database")
	}
	for raw, want := range map[string]bool{
		`{}`: true, `{"git":{}}`: true, `{"git":{"leadFixCI":true}}`: true, `not json`: true,
		`{"git":{"leadFixCI":false,"poweredByAlma":true}}`: false,
	} {
		if _, err := db.Exec(`INSERT OR REPLACE INTO app_settings (id, settings_data) VALUES ('default', ?)`, raw); err != nil {
			t.Fatal(err)
		}
		if got := h.FixCI(ctx); got != want {
			t.Errorf("%s: %v", raw, got)
		}
	}
}

// A thread without a folder has no commits to look for, and one on another
// computer none here.
func TestG471LeadCommitsNeedAFolder(t *testing.T) {
	s := newG159Server(t)
	s.herdrSvc = &herdr.Service{}
	h := &leadHost{s: s}
	for _, ref := range []string{"alma:none", "herdr:w1:p1", "herdr:0123456789abcdef/w1:p1"} {
		if h.CommitsLanded(context.Background(), lead.ParseRef(ref), []string{"9e1231c65e"}, 0) {
			t.Errorf("%s landed", ref)
		}
	}
}
