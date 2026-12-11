package toolgen

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

// G349: every ErrNode the tool model gives says why, as a fixed phrase.
func TestG349NodeWhy(t *testing.T) {
	s, db := newService(t)
	ctx := context.Background()
	add(t, db, "g", "google", "k", nil, nil, "")
	add(t, db, "odd", "Odd.Type/x", "k", nil, nil, "")
	add(t, db, "nb", "custom", "k", nil, nil, "")
	add(t, db, "hd", "custom", "k", "http://127.0.0.1:1/v1", `{"bad name":"x"}`, "")
	add(t, db, "pm", "custom", "k", "http://127.0.0.1:1/v1", nil, `available_models = '[{"id":"m","extraBody":"{\"a\":1}"}]'`)
	add(t, db, "badjson", "custom", "k", "http://127.0.0.1:1/v1", nil, `available_models = 'nope'`)
	add(t, db, "url", "openai", "k", "ftp://x", nil, "")
	for id, want := range map[string]string{
		"plugin:x": "plugin provider",
		"g":        "provider type google",
		"odd":      "provider type other",
		"nb":       "custom provider without base URL",
		"hd":       "custom headers",
		"pm":       "per-model headers or body",
		"badjson":  "available models",
		"url":      "unported request: request URL",
	} {
		_, _, err := s.Text(ctx, id, "m", "", "q", Usage{})
		if !errors.Is(err, ErrNode) || NodeWhy(err) != want {
			t.Errorf("%s: %v (why %q), want %q", id, err, NodeWhy(err), want)
		}
	}
	if NodeWhy(ErrNode) != "" || NodeWhy(fmt.Errorf("x")) != "" || keepNode(ErrNode) != ErrNode {
		t.Fatal("no why")
	}
	for typ, want := range map[string]string{"magpie-gw": "magpie-gw", "": "other", "a.b": "other", "x/y": "other", "UP": "other", "-x": "other"} {
		if got := typeWord(typ); got != want {
			t.Errorf("typeWord(%q) = %q", typ, got)
		}
	}
}
