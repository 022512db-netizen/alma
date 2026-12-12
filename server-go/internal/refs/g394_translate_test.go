package refs

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/router"
)

// G394: translate runs the tool model in Go and parses as translate.ts.
func TestG394Translate(t *testing.T) {
	var system, prompt string
	reply, ok, inGo := "", true, true
	s := &Service{Small: func(_ context.Context, sys, p string) (string, bool, bool) {
		system, prompt = sys, p
		return reply, ok && reply != "", inGo
	}}
	g := router.New("")
	s.Register(g)
	post := func(body string) (int, string, error) { return call(t, g, "POST", "/api/refs/translate", body) }

	reply = "```json\n[\"你好\", \"  \"]\n```"
	code, got, err := post(`{"segments":["hello","world",3],"target":"  Chinese  "}`)
	if err != nil || code != 200 || got != `{"translations":["你好","world"]}` {
		t.Fatalf("translate: %d %s %v", code, got, err)
	}
	if prompt != `["hello","world"]` || !strings.HasPrefix(system, "You translate user-selected passages into Chinese for in-place display. Input:") ||
		!strings.Contains(system, "If a segment is already in Chinese, return it unchanged.") {
		t.Errorf("system %q prompt %q", system, prompt)
	}

	// Prose around the array; no target is English; a long one is cut.
	reply = `Sure: ["a"] done`
	if _, got, _ := post(`{"segments":["x"]}`); got != `{"translations":["a"]}` || !strings.Contains(system, "into English for") {
		t.Errorf("prose: %s / %q", got, system)
	}
	post(`{"segments":["x"],"target":"` + strings.Repeat("y", 50) + `"}`)
	if !strings.Contains(system, "into "+strings.Repeat("y", 40)+" for") {
		t.Errorf("target not cut: %q", system)
	}

	// No array: one segment takes the text, more are unusable.
	reply = "bonjour"
	if _, got, _ := post(`{"segments":["hello"]}`); got != `{"translations":["bonjour"]}` {
		t.Errorf("single: %s", got)
	}
	for _, r := range []string{"bonjour", `["one"]`, `{"a":1}`} {
		reply = r
		if code, got, _ := post(`{"segments":["a","b"]}`); code != 502 || got != `{"error":"Translation came back unusable — try again."}` {
			t.Errorf("%s: %d %s", r, code, got)
		}
	}
	// No model answer (null): unusable too.
	reply = ""
	if code, _, _ := post(`{"segments":["a"]}`); code != 502 {
		t.Errorf("null: %d", code)
	}

	// A call Go does not make, a cut through a pair, the kill switch: Node's.
	inGo = false
	if _, _, err := post(`{"segments":["a"]}`); !errors.Is(err, httpx.ErrDefer) || httpx.DeferWhy(err) != "translate model" {
		t.Errorf("not in Go: %v", err)
	}
	inGo = true
	if _, _, err := post(`{"segments":["a"],"target":"` + strings.Repeat("y", 39) + `😀"}`); !errors.Is(err, httpx.ErrDefer) {
		t.Errorf("split pair: %v", err)
	}
	t.Setenv("ALMA_NODE_REFS_TRANSLATE", "1")
	if _, _, err := post(`{"segments":["a"]}`); !errors.Is(err, httpx.ErrDefer) {
		t.Errorf("kill switch: %v", err)
	}
}
