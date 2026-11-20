package threadshttp

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSlugSanitize(t *testing.T) {
	for in, want := range map[string]string{
		"Fix Login Bug":                   "fix-login-bug",
		"--Already--kebab--":              "already-kebab",
		"Ünïcode Name!!":                  "n-code-name",
		"İstanbul trip":                   "i-stanbul-trip",
		"KELVIN":                          "kelvin",
		"你会思考吗":                           "",
		strings.Repeat("ab-", 20) + "end": strings.TrimRight(strings.Repeat("ab-", 20)[:50], "-"),
		"a" + strings.Repeat("-", 60):     "a",
	} {
		if got := sanitizeBranchName(in); got != want {
			t.Errorf("sanitizeBranchName(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		`  "Quantum Name"  `: "quantum-name",
		`'x-y'"`:             "x-y",
		`""a""`:              "",
		" fix-it ":           "fix-it",
		` "!" `:              "",
		`"a"`:                "",
		`"`:                  "",
	} {
		got, ok := slugFromAnswer(in)
		if got != want && ok || ok != (want != "") {
			t.Errorf("slugFromAnswer(%q) = %q %v, want %q", in, got, ok, want)
		}
	}
}

func TestServeSlugFallback(t *testing.T) {
	s := &Service{}
	for body, want := range map[string]string{
		`not json`:           `{"fallback":"body"}`,
		`[]`:                 `{"fallback":"body"}`,
		`{"text":1}`:         `{"fallback":"body"}`,
		`{"text":"\ud800x"}`: `{"fallback":"surrogate"}`,
		`{"text":"name me"}`: `{"fallback":"unported"}`, // no Slugs (and no DB)
	} {
		rec := httptest.NewRecorder()
		s.ServeSlug(rec, httptest.NewRequest("POST", SlugPath, strings.NewReader(body)))
		if got := strings.TrimSpace(rec.Body.String()); rec.Code != 200 || got != want {
			t.Errorf("%s: %d %s, want %s", body, rec.Code, got, want)
		}
	}
}

func TestSlugEnabled(t *testing.T) {
	if !SlugEnabled() {
		t.Fatal("off by default")
	}
	for _, k := range []string{"ALMA_NODE_GEN_SLUG", "ALMA_NODE_GEN_OWNER", "ALMA_NODE_GEN_REGISTRY"} {
		t.Setenv(k, "1")
		if SlugEnabled() {
			t.Fatalf("%s=1 left it on", k)
		}
		t.Setenv(k, "")
	}
}
