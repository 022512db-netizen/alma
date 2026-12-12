package threadshttp

import (
	"errors"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestG420UsageWhy: the context-usage reader's deferrals say why in the
// wake (a fixed phrase), and stay ErrDefer.
func TestG420UsageWhy(t *testing.T) {
	row := func(set func(o, msg *jsonx.Object)) []any {
		o, msg := jsonx.NewObject(), jsonx.NewObject()
		msg.Set("role", "user")
		msg.Set("parts", []any{})
		o.Set("message", msg)
		o.Set("metadata", jsonx.NewObject())
		o.Set("createdAt", "2026-12-12T00:00:00.000Z")
		set(o, msg)
		return []any{o}
	}
	for want, msgs := range map[string][]any{
		"message not an object":      row(func(o, _ *jsonx.Object) { o.Set("message", "x") }),
		"row metadata not an object": row(func(o, _ *jsonx.Object) { o.Set("metadata", nil) }),
		"createdAt not strict ISO":   row(func(o, _ *jsonx.Object) { o.Set("createdAt", "yesterday") }),
		"role not a string":          row(func(_, m *jsonx.Object) { m.Set("role", float64(1)) }),
		"parts not an array":         row(func(_, m *jsonx.Object) { m.Set("parts", "p") }),
	} {
		_, err := effRows(msgs)
		if !errors.Is(err, httpx.ErrDefer) || httpx.DeferWhy(err) != want {
			t.Errorf("%s: %v (%q)", want, err, httpx.DeferWhy(err))
		}
	}
	if _, err := effRows(row(func(*jsonx.Object, *jsonx.Object) {})); err != nil {
		t.Fatal(err)
	}
	if _, err := partText(jsonx.NewObject()); httpx.DeferWhy(err) != "a part type not a string" {
		t.Errorf("part: %v", err)
	}
	if _, err := sentAtLocal("2026-12-12T00:00:00.000Z", "", "Not/AZone"); httpx.DeferWhy(err) != "host zone Go cannot read" {
		t.Errorf("zone: %v", err)
	}
}
