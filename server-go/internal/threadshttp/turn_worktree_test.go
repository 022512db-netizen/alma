package threadshttp

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBranchFromAnswer(t *testing.T) {
	for in, want := range map[string]string{
		`  "Add Dark Mode Toggle"  `: "add-dark-mode-toggle",
		`'ab'`:                       "",
		"fix_auth bug":               "fix-auth-bug",
		"":                           "",
	} {
		got, ok := branchFromAnswer(in)
		if want == "" {
			if ok {
				t.Errorf("branchFromAnswer(%q) = %q, want none", in, got)
			}
			continue
		}
		if !ok || got != want {
			t.Errorf("branchFromAnswer(%q) = %q %v, want %q", in, got, ok, want)
		}
	}
}

func TestServeWorktreeFallbacks(t *testing.T) {
	s := &Service{}
	for _, body := range []string{
		`not json`,
		`{"threadId":"t","workspaceId":"w"}`,
		`{"threadId":"","workspaceId":"w","userText":""}`,
		`{"threadId":"t","workspaceId":"w","userText":"\ud800"}`,
	} {
		rec := httptest.NewRecorder()
		s.ServeWorktree(rec, httptest.NewRequest("POST", WorktreePath, strings.NewReader(body)))
		if got := strings.TrimSpace(rec.Body.String()); got != `{"fallback":"body"}` {
			t.Errorf("%s: %s", body, got)
		}
	}
	rec := httptest.NewRecorder()
	s.ServeWorktree(rec, httptest.NewRequest("POST", WorktreePath, strings.NewReader(`{"threadId":"t","workspaceId":"w","userText":"x"}`)))
	if got := strings.TrimSpace(rec.Body.String()); got != `{"fallback":"db"}` {
		t.Errorf("no db: %s", got)
	}
}
