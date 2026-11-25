package server

import (
	"os"
	"path/filepath"
	"testing"
)

func TestG23HooksWillQuit(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "hooks.json")
	if hooksWillQuit(p) {
		t.Fatal("no file: no hook")
	}
	for body, want := range map[string]bool{
		`{"hooks":{}}`:                    false,
		`{}`:                              false,
		`{"hooks":null}`:                  false,
		`{"hooks":{"tool.before":[]}}`:    false,
		`{"hooks":{"app.willQuit":[]}}`:   true,
		`{"hooks":{"app.willQuit":null}}`: true,
		`{"hooks":[]}`:                    true,
		`[]`:                              true,
		`{"hooks":`:                       true,
	} {
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := hooksWillQuit(p); got != want {
			t.Errorf("%s: %v, want %v", body, got, want)
		}
	}
	if surrogateEscape.MatchString(`{"commandId":"aA"}`) || !surrogateEscape.MatchString(`{"commandId":"\uDC00"}`) {
		t.Fatal("surrogateEscape")
	}
}
