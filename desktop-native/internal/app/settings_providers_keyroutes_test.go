package app

import (
	"encoding/json"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// A per-model key row (alma-releases#894) sends its models split into ids
// and patterns, a blank key for a stored one, and nothing when incomplete.
func TestProvKeyRoutesBody(t *testing.T) {
	rows := provKeyRowsFrom([]api.ProvKeyRoute{{ID: "r1", Name: "GPT", Models: []string{"gpt-4o"}, ModelPatterns: []string{"o3*"}, HasKey: true}})
	if rows[0].models != "gpt-4o, o3*" || !rows[0].hasKey || rows[0].key != "" {
		t.Fatalf("row = %+v", rows[0])
	}
	rows = append(rows,
		&provKeyRow{id: "r2", models: "claude-*,claude-opus-4  ", key: " sk-c "},
		&provKeyRow{id: "r3", models: "gemini-2.5-pro"}, // no key yet
		&provKeyRow{id: "r4", key: "sk-x"},              // no models yet
	)
	b, _ := json.Marshal(provKeyRoutesBody(rows))
	want := `[{"apiKey":"","id":"r1","modelPatterns":["o3*"],"models":["gpt-4o"],"name":"GPT"},{"apiKey":"sk-c","id":"r2","modelPatterns":["claude-*"],"models":["claude-opus-4"]}]`
	if string(b) != want {
		t.Fatalf("body = %s\nwant %s", b, want)
	}
	if provKeyRoutesBody(rows[2:]) != nil {
		t.Fatal("no complete row must send null")
	}
	var p api.ProvConfig
	if err := json.Unmarshal([]byte(`{"id":"x","keyRoutes":[{"id":"r1","apiKey":"","models":["a"],"hasKey":true}]}`), &p); err != nil || len(p.KeyRoutes) != 1 || !p.KeyRoutes[0].HasKey {
		t.Fatalf("decode = %+v, %v", p.KeyRoutes, err)
	}
}
