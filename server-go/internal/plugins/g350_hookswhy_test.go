package plugins

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/routetest"
)

// G350: "plugins enabled" says which kinds of live call keep the enabled
// plugins from being dormant, as fixed words (no plugin id).
func TestG350HooksWhy(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "plugins")
	db := routetest.DB(t, schemaSQL)
	pa := writePlugin(t, dir, "secret-one", "1.0.0", "")
	writePlugin(t, dir, "secret-two", "1.0.0", "")
	if err := presync(ctx, db, mustList(t, dir)); err != nil {
		t.Fatal(err)
	}
	why := func() string {
		t.Helper()
		noFPMemo(t)
		return ReadSet(ctx, db, dir).HooksWhy
	}
	if w := why(); w != "no live store" {
		t.Fatal(w)
	}
	liveFile(t)
	if w := why(); w != "not reported" {
		t.Fatal(w)
	}
	noFPMemo(t)
	if err := NoteLive(dir, []LiveReport{
		{ID: "secret-one", Live: []string{"events.on", "ui.createStatusBarItem"}},
		{ID: "secret-two", Live: []string{"tools.register", "events.once", "ui.showNotification", "x.y"}},
	}, nil); err != nil {
		t.Fatal(err)
	}
	if w := why(); w != "UI at launch, hooks, other, status bar, tools" {
		t.Fatal(w)
	}
	// A changed plugin's report is not believed.
	if err := os.WriteFile(filepath.Join(pa, "main.js"), []byte("// changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if w := why(); w != "UI at launch, changed since report, hooks, other, tools" {
		t.Fatal(w)
	}
}
