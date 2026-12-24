package herdr

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"
)

const pullJSON = `{"number":12,"url":"https://github.com/a/b/pull/12","title":"Login","state":"OPEN","isDraft":false,"headRefName":"fix","headRefOid":"abc","baseRefName":"main","mergeable":"MERGEABLE","reviewDecision":"",
"createdAt":"2026-12-24T10:00:00Z","autoMergeRequest":{"mergeMethod":"SQUASH"},"statusCheckRollup":[
{"__typename":"CheckRun","workflowName":"CI","name":"unit","status":"COMPLETED","conclusion":"FAILURE","startedAt":"2026-12-24T10:01:00Z","completedAt":"2026-12-24T10:05:00Z"},
{"__typename":"CheckRun","workflowName":"CI","name":"lint","status":"COMPLETED","conclusion":"FAILURE","startedAt":"2026-12-24T10:01:00Z","completedAt":"2026-12-24T10:02:00Z"},
{"__typename":"CheckRun","workflowName":"CI","name":"lint","status":"COMPLETED","conclusion":"SUCCESS","startedAt":"2026-12-24T10:07:00Z","completedAt":"2026-12-24T10:08:00Z"},
{"__typename":"CheckRun","workflowName":"CI","name":"e2e","status":"IN_PROGRESS","conclusion":"","startedAt":"2026-12-24T10:01:00Z","completedAt":"0001-01-01T00:00:00Z"},
{"__typename":"StatusContext","context":"deploy","state":"SUCCESS","startedAt":"2026-12-24T10:03:00Z"}]}`

func msOf(s string) int64 { return ghTime(s) }

func TestParsePull(t *testing.T) {
	p := parsePull(pullJSON)
	if p == nil {
		t.Fatal("nil")
	}
	if p.Number != 12 || p.State != "OPEN" || p.Title != "Login" || p.Head != "abc" || !p.AutoMerge || p.Draft || p.Checks != "failure" || p.ChecksOver {
		t.Fatalf("%+v", p)
	}
	// The lint that failed was run again and passed.
	if !reflect.DeepEqual(p.Failed, []string{"unit"}) || p.FailedAt != msOf("2026-12-24T10:05:00Z") || p.Created != msOf("2026-12-24T10:00:00Z") {
		t.Fatalf("failed %v at %d, created %d", p.Failed, p.FailedAt, p.Created)
	}
	if p.PR.Val("branch") != "fix" || p.PR.Val("checks") != "failure" || p.PR.Val("base") != "main" {
		t.Fatalf("pr %v", p.PR.Keys())
	}
	none := parsePull(`{"number":1,"url":"u","headRefName":"x","state":"MERGED","statusCheckRollup":[],"autoMergeRequest":null}`)
	if none == nil || none.Checks != "" || !none.ChecksOver || none.AutoMerge || none.State != "MERGED" {
		t.Fatalf("%+v", none)
	}
	if parsePull("no") != nil {
		t.Fatal("read from no JSON")
	}
}

func TestPullByAddress(t *testing.T) {
	const u = "https://github.com/a/b/pull/12"
	now := int64(1_000_000)
	var calls []string
	answer := func(args []string) (string, error) { return pullJSON, nil }
	s := &Service{}
	s.prs.nowMS = func() int64 { return now }
	s.prs.run = func(_ context.Context, cmd string, args []string, cwd string) (string, error) {
		if cmd != "gh" || cwd == "" {
			t.Errorf("%s in %q", cmd, cwd)
		}
		calls = append(calls, strings.Join(args, " "))
		return answer(args)
	}
	ctx := context.Background()
	look := func(since int64, wantOK, want bool, wantCalls int) {
		t.Helper()
		calls = nil
		p, ok := s.Pull(ctx, u, since)
		if ok != wantOK || (p != nil) != want || len(calls) != wantCalls {
			t.Fatalf("%v %v after %q", p, ok, calls)
		}
	}
	// A gh without auto-merge is asked without it, from then on.
	answer = func(args []string) (string, error) {
		if strings.Contains(args[len(args)-1], "autoMergeRequest") {
			return "", &runError{stderr: `Unknown JSON field: "autoMergeRequest"`}
		}
		return pullJSON, nil
	}
	look(0, true, true, 2)
	look(0, true, true, 0)
	now += 5_000
	look(now, true, true, 1) // from before it was asked for
	now += pullTTL
	look(0, true, true, 1)
	// None there.
	now += pullTTL
	answer = func([]string) (string, error) {
		return "", &runError{stderr: "GraphQL: Could not resolve to a PullRequest with the number of 12. (repository.pullRequest)"}
	}
	look(0, true, false, 1)
	// Off the network: not known, and asked again next time.
	now += pullTTL
	answer = func([]string) (string, error) { return "", &runError{stderr: "error connecting to api.github.com"} }
	look(0, false, false, 1)
	look(0, false, false, 1)
	// Signed out: left alone for a while.
	answer = func([]string) (string, error) { return "", &runError{stderr: "run gh auth login"} }
	look(0, false, false, 1)
	look(0, false, false, 0)
	now += 300_000
	answer = func([]string) (string, error) { return strings.Replace(pullJSON, "OPEN", "MERGED", 1), nil }
	look(0, true, true, 1)
	now += 24 * 60 * 60_000
	look(now, true, true, 0) // merged is merged
}

func TestCommitsLanded(t *testing.T) {
	dir, far := t.TempDir(), t.TempDir()
	landedGitT(t, far, "init", "-q", "--bare", "-b", "main")
	landedGitT(t, dir, "init", "-q", "-b", "main")
	landedGitT(t, dir, "remote", "add", "origin", far)
	sha := func(ref string) string {
		out, err := landedGit(context.Background(), []string{"rev-parse", ref}, dir)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(out)
	}
	commit := func(msg string) string {
		landedGitT(t, dir, "commit", "-q", "--allow-empty", "-m", msg)
		return sha("HEAD")
	}
	ctx, s := context.Background(), &Service{}
	since := time.Now().Add(-time.Minute).UnixMilli()
	a := commit("a")
	if s.CommitsLanded(ctx, dir, []string{a}, since) {
		t.Fatal("landed without a remote branch")
	}
	landedGitT(t, dir, "push", "-q", "origin", "main")
	b := commit("b")
	for _, c := range []struct {
		name  string
		shas  []string
		since int64
		want  bool
	}{
		{"pushed", []string{a[:10]}, since, true},
		{"not pushed", []string{b}, since, false},
		{"one of two", []string{a, b}, since, false},
		{"no such commit beside it", []string{a, "abc1234def"}, since, true},
		{"only that", []string{"abc1234def"}, since, false},
		{"older than the thread", []string{a}, time.Now().Add(time.Hour).UnixMilli(), false},
		{"none", nil, since, false},
	} {
		if got := s.CommitsLanded(ctx, dir, c.shas, c.since); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
	if s.CommitsLanded(ctx, "", []string{a}, since) || s.CommitsLanded(ctx, t.TempDir(), []string{a}, since) {
		t.Error("landed outside a repository")
	}
}
