package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// The same cases the TS reference (shared/lib/noOutputReply.test.ts), iOS and
// Android are tested against.
func TestN4SilentReplySharedCases(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "shared", "lib", "noOutputReply.cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases struct {
		Text []struct {
			Text   string `json:"text"`
			Whole  bool   `json:"whole"`
			Prefix bool   `json:"prefix"`
			Any    bool   `json:"any"`
		} `json:"text"`
		Messages []struct {
			Name            string          `json:"name"`
			Role            string          `json:"role"`
			Parts           json.RawMessage `json:"parts"`
			Metadata        json.RawMessage `json:"metadata"`
			Silent          bool            `json:"silent"`
			SilentStreaming bool            `json:"silentStreaming"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases.Text) < 20 || len(cases.Messages) < 8 {
		t.Fatalf("too few cases: %d text, %d messages", len(cases.Text), len(cases.Messages))
	}
	for _, c := range cases.Text {
		if got := n4IsWholeNoOutputSentinel(c.Text); got != c.Whole {
			t.Errorf("whole(%q) = %v, want %v", c.Text, got, c.Whole)
		}
		if got := n4CouldBecomeNoOutputSentinel(c.Text); got != c.Prefix {
			t.Errorf("prefix(%q) = %v, want %v", c.Text, got, c.Prefix)
		}
		if got := n4IsNoOutputSentinel(c.Text); got != c.Any {
			t.Errorf("any(%q) = %v, want %v", c.Text, got, c.Any)
		}
	}
	for _, c := range cases.Messages {
		role, _ := json.Marshal(c.Role)
		doc := `{"id":"m","message":{"id":"m","role":` + string(role) + `,"parts":` + string(c.Parts) + `},"metadata":` + string(c.Metadata) + `}`
		var m api.Message
		if err := json.Unmarshal([]byte(doc), &m); err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		if got := n4IsSilentReply(&m, false); got != c.Silent {
			t.Errorf("%s: silent = %v, want %v", c.Name, got, c.Silent)
		}
		if got := n4IsSilentReply(&m, true); got != c.SilentStreaming {
			t.Errorf("%s: silent while streaming = %v, want %v", c.Name, got, c.SilentStreaming)
		}
	}
}
