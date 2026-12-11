package plugins

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/routetest"
)

// G349: an unknown plugin set says why, as a fixed phrase (never a
// plugin's id or a manifest's value).
func TestG349ReadSetWhy(t *testing.T) {
	ctx := context.Background()
	db := routetest.DB(t, schemaSQL)
	why := func(dir string, d any) string {
		t.Helper()
		var s Set
		if d == nil {
			s = ReadSet(ctx, nil, dir)
		} else {
			s = ReadSet(ctx, db, dir)
		}
		if s.Known {
			t.Fatalf("%s: known", dir)
		}
		return s.Why
	}

	dir := filepath.Join(t.TempDir(), "plugins")
	writePlugin(t, dir, "secret-name", "1.0.0", `,"homepage":"https://exämple.invalid/x"`)
	if w := why(dir, db); w != "manifest unsure: homepage" {
		t.Fatal(w)
	}

	dir = filepath.Join(t.TempDir(), "plugins")
	writePlugin(t, dir, "a", "1.0.0", `,"author":{"name":"n","url":"https://exämple.invalid"}`)
	if w := why(dir, db); w != "manifest unsure: author" {
		t.Fatal(w)
	}

	dir = filepath.Join(t.TempDir(), "plugins")
	writePlugin(t, dir, "b", "1.0.0", "")
	if w := why(dir, nil); w != "no DB" {
		t.Fatal(w)
	}
	// Two directories with one manifest id.
	other := filepath.Join(dir, "b-copy")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "manifest.json"), []byte(manifestJSON("b", "1.0.0", "")), 0o644); err != nil {
		t.Fatal(err)
	}
	if w := why(dir, db); w != "duplicate plugin id" {
		t.Fatal(w)
	}

	dir = filepath.Join(t.TempDir(), "plugins")
	d := writePlugin(t, dir, "c", "1.0.0", "")
	if err := os.WriteFile(filepath.Join(d, "manifest.json"), []byte{'{', 0xff, '}'}, 0o644); err != nil {
		t.Fatal(err)
	}
	if w := why(dir, db); w != "manifest not UTF-8" {
		t.Fatal(w)
	}
	if err := os.WriteFile(filepath.Join(d, "manifest.json"), []byte(manifestJSON("c", "1.0.0", `,"license":"\`+"u"+`d800"`)), 0o644); err != nil {
		t.Fatal(err)
	}
	if w := why(dir, db); w != "manifest surrogate escape" {
		t.Fatal(w)
	}

	// A plain manifest is known, with no why.
	dir = filepath.Join(t.TempDir(), "plugins")
	writePlugin(t, dir, "ok", "1.0.0", `,"homepage":"https://example.invalid/x"`)
	if s := ReadSet(ctx, db, dir); !s.Known || s.Why != "" {
		t.Fatalf("%+v", s)
	}
}
