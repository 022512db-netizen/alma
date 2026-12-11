package presentations

import (
	"path/filepath"
	"runtime"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func noRoles(string) ([]string, bool) { return nil, false }

func TestValidate(t *testing.T) {
	root := t.TempDir()
	out := filepath.Join(root, "decks", "d.pptx")
	run := func(id string, roles func(string) ([]string, bool)) (string, bool) {
		t.Helper()
		return Validate(root, id, roles)
	}

	writeState(t, root, "ok", deck("ok", out, "2026-01-02T00:00:00Z", nil))
	rel := "decks/d.pptx"
	if runtime.GOOS == "windows" {
		rel = `decks\\d.pptx` // JSON of path.win32.relative's decks\d.pptx
	}
	if got, ok := run("ok", noRoles); !ok || got != `{"valid":true,"errors":[],"warnings":[],"slide_count":1,"output_path":"`+rel+`"}` {
		t.Fatalf("ok: %v %s", ok, got)
	}

	for name, body := range map[string]string{
		"relout":  deck("relout", "d.pptx", "2026-01-02T00:00:00Z", nil),
		"bom":     "\uFEFF" + deck("bom", out, "2026-01-02T00:00:00Z", nil),
		"badjson": `{"version":1`,
		"schema":  deck("schema", out, "2026-01-02T00:00:00Z", func(o *jsonx.Object) { o.Set("version", 2.0) }),
		"kelvin":  deck("kelvin", out, "2026-01-02T00:00:00Z", setElements(`[{"type":"svg","id":"s","x":0,"y":0,"w":1,"h":1,"svg":"<svg>\u212a</svg>","altText":"a"}]`)),
		"dotI":    deck("dotI", out, "2026-01-02T00:00:00Z", setElements(`[{"type":"text","id":"t\u0130tle","x":0,"y":0,"w":1,"h":1,"text":"x"}]`)),
	} {
		writeState(t, root, name, body)
		if got, ok := run(name, noRoles); ok {
			t.Errorf("%s: want Node, got %s", name, got)
		}
	}
	if got, ok := run("missing", noRoles); ok {
		t.Errorf("missing: want Node, got %s", got)
	}
	if _, ok := Validate("rel", "ok", noRoles); ok {
		t.Error("relative root: want Node")
	}
}
