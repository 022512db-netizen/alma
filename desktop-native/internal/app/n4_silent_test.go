package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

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

// n4CouldBecomeNoOutputSentinel's fast path agrees with the regexp form it
// replaced, on the shared cases and on long and odd texts.
func TestN4CouldBecomeMatchesRegexp(t *testing.T) {
	lead := regexp.MustCompile(`^[\s"'` + "`" + `*_“”「」『』]*`)
	spaces := regexp.MustCompile(`^\s+`)
	ref := func(text string) bool {
		if strings.TrimSpace(text) == "" {
			return false
		}
		t := lead.ReplaceAllString(text, "")
		bracketed := strings.HasPrefix(t, "(") || strings.HasPrefix(t, "（")
		if bracketed {
			_, size := utf8.DecodeRuneInString(t)
			t = spaces.ReplaceAllString(t[size:], "")
		}
		lower := strings.ToLower(t)
		if lower == "" {
			return true
		}
		for _, w := range n4NoOutputWordList {
			if strings.HasPrefix(w, lower) {
				return true
			}
			if !strings.HasPrefix(lower, w) {
				continue
			}
			rest := lower[len(w):]
			if bracketed && n4NoOutputStrayRest.MatchString(rest) || !bracketed && n4NoOutputTrailOnly.MatchString(rest) {
				return true
			}
		}
		return false
	}
	texts := []string{"", " ", "(", "（", "  （ 无输", "No Output", "NO OUTPUT。", "(no output京)", "(no output) and more",
		"nothing to report" + strings.Repeat(" ", 40), "nothing to report" + strings.Repeat(" ", 40) + "x",
		"“「" + strings.Repeat("\t", 30) + "no output", "(" + strings.Repeat(" ", 40) + "无输出）", strings.Repeat("İ", 20) + "no output",
		"Here is the answer you asked for, with a lot of words in it.", "出力なし" + strings.Repeat("。", 20), "(no output" + strings.Repeat("é", 20) + ")",
		"no outputs", "無輸出\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n", "**no output**", "`(nothing to report)`  "}
	words := append([]string{" ", "(", "）", "\n", "*", "x", "é", "İ", "。"}, n4NoOutputWordList...)
	for i := range 2000 {
		var b strings.Builder
		for j := range 1 + i%9 {
			b.WriteString(words[(i*7+j*13+i/9)%len(words)])
		}
		texts = append(texts, b.String())
	}
	for _, s := range texts {
		if got, want := n4CouldBecomeNoOutputSentinel(s), ref(s); got != want {
			t.Errorf("%q: %v, regexp %v", s, got, want)
		}
	}
}
