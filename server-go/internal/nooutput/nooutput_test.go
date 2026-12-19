package nooutput

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// The same cases the TS reference (shared/lib/noOutputReply.test.ts), the
// desktop, iOS and Android are tested against.
func TestSharedCases(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "shared", "lib", "noOutputReply.cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases struct {
		Text []struct {
			Text  string `json:"text"`
			Whole bool   `json:"whole"`
			Any   bool   `json:"any"`
		} `json:"text"`
		Messages []struct {
			Name     string          `json:"name"`
			Role     string          `json:"role"`
			Parts    json.RawMessage `json:"parts"`
			Metadata json.RawMessage `json:"metadata"`
			Silent   bool            `json:"silent"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases.Text) < 20 || len(cases.Messages) < 8 {
		t.Fatalf("too few cases: %d text, %d messages", len(cases.Text), len(cases.Messages))
	}
	for _, c := range cases.Text {
		if got := IsWholeSentinel(c.Text); got != c.Whole {
			t.Errorf("whole(%q) = %v, want %v", c.Text, got, c.Whole)
		}
		if got := IsSentinel(c.Text); got != c.Any {
			t.Errorf("any(%q) = %v, want %v", c.Text, got, c.Any)
		}
	}
	for _, c := range cases.Messages {
		role, _ := json.Marshal(c.Role)
		msg, err := jsonx.Parse([]byte(`{"role":` + string(role) + `,"parts":` + string(c.Parts) + `}`))
		if err != nil {
			t.Fatal(err)
		}
		var md any
		if len(c.Metadata) > 0 {
			if md, err = jsonx.Parse(c.Metadata); err != nil {
				t.Fatal(err)
			}
		}
		if got := IsSilentReply(msg, md); got != c.Silent {
			t.Errorf("%s: silent = %v, want %v", c.Name, got, c.Silent)
		}
	}
}
