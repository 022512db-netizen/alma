package herdrtranscript

import (
	"math/rand"
	"regexp"
	"strings"
	"testing"
)

// The regexps envValue stands in for.
var envRegexps = []struct {
	re   *regexp.Regexp
	keys []string
}{
	{regexp.MustCompile(`(?:^|` + jsS + `)(?:HERDR_PANE_ID|HC_TERMINAL_ID)=(` + jsNS + `+)`), []string{"HERDR_PANE_ID=", "HC_TERMINAL_ID="}},
	{regexp.MustCompile(`(?:^|` + jsS + `)CODEX_HOME=(` + jsNS + `+)`), []string{"CODEX_HOME="}},
	{regexp.MustCompile(`(?:^|` + jsS + `)HC_TERMINAL_ID=(` + jsNS + `+)`), []string{"HC_TERMINAL_ID="}},
	{regexp.MustCompile(`(?:^|` + jsS + `)HERDR_PANE_ID=(` + jsNS + `+)`), []string{"HERDR_PANE_ID="}},
}

// randomCommand is a command line and environment made of the pieces
// that matter: the keys, spaces of every kind, line breaks, broken
// UTF-8, and resume in any case.
func randomCommand(r *rand.Rand) string {
	pieces := []string{
		"HERDR_PANE_ID=", "HC_TERMINAL_ID=", "CODEX_HOME=", "HERDR_PANE_ID", "=", "X", "w1-p2", "/h/.codex",
		" ", "\t", "\n", "\r", "\v", "\f", "\u00a0", "\u1680", "\u2000", "\u2005", "\u200a", "\u200b", "\u2028", "\u2029",
		"\u202f", "\u205f", "\u3000", "\ufeff", "\xc2", "\xa0", "\xe3\x80", "\x80", "\xff", "é", "中",
		"resume", "RESUME", "ReSuMe", "re\u017fume", "0199aaaa-0000-7000-8000-000000000001", "codex", "app-server", "--managed-daemon",
	}
	var b strings.Builder
	for n := r.Intn(14); n >= 0; n-- {
		b.WriteString(pieces[r.Intn(len(pieces))])
	}
	return b.String()
}

// TestEnvValueLikeRegexp: envValue finds what the regexp does, and the
// prefilters never turn a match away.
func TestEnvValueLikeRegexp(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for i := 0; i < 300_000; i++ {
		s := randomCommand(r)
		if i < 3 {
			s = []string{"", "HERDR_PANE_ID=", "x HC_TERMINAL_ID=a HERDR_PANE_ID=b"}[i]
		}
		for _, e := range envRegexps {
			m := e.re.FindStringSubmatch(s)
			v, ok := envValue(s, e.keys...)
			if ok != (m != nil) || (ok && v != m[1]) {
				t.Fatalf("%q in %q: envValue %q %v, regexp %q", e.keys, s, v, ok, m)
			}
		}
		if reResumeID.MatchString(s) && !hasFoldResume(s) {
			t.Fatalf("hasFoldResume missed %q", s)
		}
		if reResume.MatchString(s) && !strings.Contains(s, "resume") {
			t.Fatalf("resume missed %q", s)
		}
		if reAppServer.MatchString(s) && !strings.Contains(s, "app-server") {
			t.Fatalf("app-server missed %q", s)
		}
		if reDaemon.MatchString(s) && !strings.Contains(s, "--managed-daemon") {
			t.Fatalf("--managed-daemon missed %q", s)
		}
	}
}
