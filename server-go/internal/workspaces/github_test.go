package workspaces

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestParsePRJSON(t *testing.T) {
	cases := []struct {
		in   string
		st   prParse
		want string
	}{
		{`{"number":7,"url":"u","title":"t","body":"","state":"OPEN","isDraft":false,"mergeable":"","headRefName":"h","baseRefName":"main","additions":1,"deletions":2,"changedFiles":3,"reviewDecision":"","statusCheckRollup":[]}`, prOK,
			`{"number":7,"url":"u","title":"t","body":"","state":"OPEN","isDraft":false,"mergeable":"UNKNOWN","headRefName":"h","baseRefName":"main","additions":1,"deletions":2,"changedFiles":3,"reviewDecision":null,"checksStatus":null}`},
		{`{"state":"MERGED","statusCheckRollup":[{"status":"COMPLETED","conclusion":"SUCCESS"}]}`, prOK,
			`{"body":"","state":"MERGED","mergeable":"UNKNOWN","reviewDecision":null,"checksStatus":"SUCCESS"}`},
		{`{"statusCheckRollup":[{"status":"COMPLETED","conclusion":"SUCCESS"},{"status":"IN_PROGRESS"},{"status":"COMPLETED","conclusion":"CANCELLED"}]}`, prOK,
			`{"body":"","mergeable":"UNKNOWN","reviewDecision":null,"checksStatus":"FAILURE"}`},
		{`{"statusCheckRollup":[1,"x",[]]}`, prOK, `{"body":"","mergeable":"UNKNOWN","reviewDecision":null,"checksStatus":"PENDING"}`},
		{`{"statusCheckRollup":5,"body":"b","reviewDecision":"APPROVED"}`, prOK, `{"body":"b","mergeable":"UNKNOWN","reviewDecision":"APPROVED","checksStatus":null}`},
		{`[1]`, prOK, `{"body":"","mergeable":"UNKNOWN","reviewDecision":null,"checksStatus":null}`},
		{`null`, prThrow, ""},
		{`{"statusCheckRollup":[null]}`, prThrow, ""},
		{`{"statusCheckRollup":"x"}`, prThrow, ""},
		{`{bad`, prThrow, ""},
		{``, prThrow, ""},
		{`{"statusCheckRollup":{"length":1}}`, prDefer, ""},
		{`{"title":"\ud800"}`, prDefer, ""},
		{"{\"title\":\"\xff\"}", prDefer, ""},
	}
	for _, c := range cases {
		got, st := parsePRJSON(c.in)
		if st != c.st {
			t.Fatalf("%q: state %d, want %d", c.in, st, c.st)
		}
		if st == prOK && jsonx.MarshalString(got) != c.want {
			t.Fatalf("%q:\n got %s\nwant %s", c.in, jsonx.MarshalString(got), c.want)
		}
	}
}

func TestPRColumns(t *testing.T) {
	info, _ := parsePRJSON(`{"number":7,"url":null,"state":"OPEN"}`)
	cols, vals, ok := prColumns(info)
	if !ok || strings.Join(cols, ",") != "pr_number,pr_url,pr_state" || len(vals) != 3 || vals[0] != float64(7) || vals[1] != nil {
		t.Fatalf("%v %v %v", ok, cols, vals)
	}
	info, _ = parsePRJSON(`{"number":true}`)
	if _, _, ok := prColumns(info); ok {
		t.Fatal("a boolean prNumber was accepted")
	}
}

func TestParseIntPositive(t *testing.T) {
	for s, want := range map[string]bool{"0\n": false, "3\n": true, " 12abc": true, "": false, "-2": false, "+4": true, "007": true, "x1": false, "00": false} {
		if parseIntPositive(s) != want {
			t.Errorf("%q: %v", s, !want)
		}
	}
}

func TestPRNumber(t *testing.T) {
	for _, c := range []struct {
		v      any
		s      string
		truthy bool
		ok     bool
	}{{nil, "", false, true}, {int64(0), "0", false, true}, {int64(12), "12", true, true}, {float64(3), "3", true, true}, {"12", "", false, false}} {
		ws := &workspace{obj: obj("prNumber", c.v)}
		s, truthy, ok := prNumber(ws)
		if ok != c.ok || truthy != c.truthy || (truthy && s != c.s) {
			t.Errorf("%v: %q %v %v", c.v, s, truthy, ok)
		}
	}
}

// fakeGh writes an executable gh script; its output is chosen by the
// arguments, in the shell.
func fakeGh(t *testing.T, script string) *gh {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell-script gh")
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "gh")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	return &gh{path: p, found: true, dir: dir}
}

func TestRunGh(t *testing.T) {
	g := fakeGh(t, `case "$1" in
ok) printf 'out' ;;
err) printf 'bad thing' >&2; exit 1 ;;
quiet) exit 3 ;;
big) head -c 9000000 /dev/zero ;;
sig) kill -9 $$ ;;
esac
`)
	if out, msg, ok := g.runGh(true, "ok"); !ok || msg != "" || out != "out" {
		t.Fatalf("ok: %q %q %v", out, msg, ok)
	}
	if _, msg, ok := g.runGh(true, "err"); !ok || msg != "bad thing" {
		t.Fatalf("err: %q %v", msg, ok)
	}
	if _, msg, ok := g.runGh(true, "quiet"); !ok || msg != "gh command failed with code 3" {
		t.Fatalf("quiet: %q %v", msg, ok)
	}
	if _, msg, ok := g.runGh(true, "sig"); !ok || msg != "gh command failed with code null" {
		t.Fatalf("sig: %q %v", msg, ok)
	}
	if _, msg, ok := g.runGh(true, "big"); !ok || msg != "gh big output exceeded 8MB — aborted to avoid OOM (cwd="+g.dir+")" {
		t.Fatalf("big: %q %v", msg, ok)
	}
	if _, msg, ok := (&gh{dir: g.dir}).runGh(true, "ok"); !ok || msg != "GH_NOT_INSTALLED" {
		t.Fatalf("not installed: %q %v", msg, ok)
	}
	if _, _, ok := (&gh{path: filepath.Join(g.dir, "missing"), found: true, dir: g.dir}).runGh(true, "ok"); ok {
		t.Fatal("a spawn that did not start was answered")
	}
	if so, se, msg, ok := g.runGhWithStderr("err"); !ok || msg != "" || so != "" || se != "bad thing" {
		t.Fatalf("withStderr err: %q %q %q %v", so, se, msg, ok)
	}
	if _, _, msg, ok := g.runGhWithStderr("quiet"); !ok || msg != "gh command failed with code 3" {
		t.Fatalf("withStderr quiet: %q %v", msg, ok)
	}
}

func TestFailedCILogs(t *testing.T) {
	g := fakeGh(t, `case "$1 $2" in
"pr view") printf '{"headRefName":"feat"}' ;;
"run list") [ "$3 $4" = "--branch feat" ] || exit 9; cat "$(dirname "$0")/runs" ;;
"run view") case "$4" in
  --log-failed) cat "$(dirname "$0")/failed" ;;
  --log) printf '  \n' >&2 ;;
  *) cat "$(dirname "$0")/plain" ;;
  esac ;;
esac
`)
	write := func(name, data string) {
		if err := os.WriteFile(filepath.Join(g.dir, name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("runs", `[{"databaseId":42}]`)
	write("failed", "\n step failed \n")
	write("plain", "")
	logs, id, msg, ok := g.failedCILogs("7")
	if !ok || msg != "" || logs != "step failed" || id != float64(42) {
		t.Fatalf("failed logs: %q %v %q %v", logs, id, msg, ok)
	}
	write("failed", "")
	write("plain", "run summary\n")
	if logs, _, _, _ := g.failedCILogs("7"); logs != "run summary" {
		t.Fatalf("plain fallback: %q", logs)
	}
	write("plain", "")
	if logs, _, msg, ok := g.failedCILogs("7"); !ok || msg != "" || logs != "No logs available for this run." {
		t.Fatalf("no logs: %q %q %v", logs, msg, ok)
	}
	for _, runs := range []string{"[]", "null", `""`} {
		write("runs", runs)
		if logs, id, _, ok := g.failedCILogs("7"); !ok || logs != "No failed CI runs found." || id != nil {
			t.Fatalf("%s: %q %v %v", runs, logs, id, ok)
		}
	}
	for _, runs := range []string{"{}", `[{"databaseId":"1"}]`, "[null]", "{bad"} {
		write("runs", runs)
		if _, _, _, ok := g.failedCILogs("7"); ok {
			t.Fatalf("%s: answered, want defer", runs)
		}
	}
}
