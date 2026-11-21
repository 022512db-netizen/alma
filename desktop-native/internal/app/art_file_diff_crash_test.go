package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// artFileCrashFiles are working-tree changes whose lines carry what a
// shaper can trip on: control characters, line and paragraph separators,
// bidi overrides, joiners, combining storms, invalid UTF-8, BOMs,
// noncharacters, color emoji, long lines and many lines.
func artFileCrashFiles() map[string]string {
	var many strings.Builder
	for i := 0; i < 1990; i++ {
		many.WriteString("const v" + itoa(i) + " = \"值 " + strings.Repeat("x", i%300) + "\";\n")
	}
	var wide strings.Builder
	for i := 0; i < 400; i++ {
		wide.WriteString(strings.Repeat("👨‍👩‍👧‍👦漢字abc\t", 60) + "\n")
	}
	var hunks strings.Builder
	for i := 0; i < 400; i++ {
		switch i % 40 {
		case 0:
			hunks.WriteString("\tx := map[string]int{\"a\": 1, \"b\": 2} // 注释 " + strings.Repeat("长", i%7*20) + "\n")
		case 1:
			hunks.WriteString("}\n")
		default:
			hunks.WriteString("// filler " + itoa(i) + "\n")
		}
	}
	zalgo := "Z" + strings.Repeat("\u0301\u0336\u0352\u035c", 400) + "end"
	return map[string]string{
		"ctl.txt":       "a\rb\r\rc\fd\ve\x1b[31mred\x1b[0m\x7f\x01\x02\x03 end\n\r\n",
		"crlf-only.txt": strings.Repeat("x\r", 50) + "\n",
		"seps.txt":      "line\u2028sep\u2029para\u0085nel end\n",
		"bidi.txt":      "abc\u202edcba\u202c \u2066iso\u2069 \u200f\u200e שלום عربي mixed 123\n",
		"zw.txt":        "a\u200bb\u200cc\u200dd\ufeffe \u2060 \u00ad soft\n\ufeffbom start\n",
		"emoji.md":      "👨‍👩‍👧‍👦 🏳️‍🌈 👍🏽 🇨🇳 🧑🏿‍🚀 #️⃣ ❤️ \U0001F9D1\u200D\U0001F4BB\n" + strings.Repeat("😀", 900) + "\n",
		"zalgo.txt":     zalgo + "\n",
		"bad-utf8.txt":  "ok \xff\xfe\xfd bad \xc3\x28 \xed\xa0\x80 surrogate\n",
		"nonchar.txt":   "\uffff\ufffe\U0010FFFF \U000E0001\U000E0041 tag \uE000 pua \ufffd repl\n",
		"vs.txt":        "a\ufe0f\ufe0e︎ 葛\U000E0100 \u0600\u0601 arabic number\n",
		"long.css":      strings.Repeat("a{b:c}", 160) + "\n" + strings.Repeat("长", 999) + "\n",
		"many.ts":       many.String(),
		"wide.go":       wide.String(),
		"hunks.go":      hunks.String(),
		"bin.dat":       "\x00\x01\x02\x03 PNG\x00\xff",
		"nul-late.txt":  strings.Repeat("text\n", 50) + "a\x00b\n",
		"no-eol.txt":    "last",
		"lone-cr.txt":   "\r",
		"html.html":     "<!doctype html>\n<script>\n\tconst s = `${a}\u2028`; // 注释\n</script>\n<style>a{}</style>\n",
		"deep.json":     strings.Repeat("[", 900) + strings.Repeat("]", 900) + "\n",
		"str.go":        "package x\n\nvar s = \"" + strings.Repeat("\\\"", 400) + "\n/* unterminated\n",
		"md.md":         "```go\n" + strings.Repeat("`", 500) + "\n" + strings.Repeat("*_", 400) + "\n",
		"sql.sql":       "-- " + strings.Repeat("'", 500) + "\n" + "SELECT '" + strings.Repeat("\\'", 300) + "\n",
		"py.py":         "x = '''\n" + strings.Repeat("\"\"\"", 200) + "\n" + "r'\\'\n",
		"yaml.yaml":     "a: |\n  " + strings.Repeat("- ", 450) + "\n",
		"rs.rs":         "let r = r#####\"" + strings.Repeat("#", 600) + "\n",
		"sh.sh":         "echo $(( " + strings.Repeat("(", 400) + "\n",
	}
}

// artFileCrashRepo is a repository with every artFileCrashFiles file
// committed once and changed in the working tree, half of them staged,
// some untracked.
func artFileCrashRepo(t *testing.T) (string, []api.ArtGitChange) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@b.c",
			"GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@b.c")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	write := func(name, body string) {
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run("init", "-q", "-b", "main")
	files := artFileCrashFiles()
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	for i, n := range names {
		if i%5 == 4 {
			continue // left untracked
		}
		write(n, "seed\n"+files[n])
	}
	run("add", "-A")
	run("commit", "-q", "-m", "seed")
	var changes []api.ArtGitChange
	for i, n := range names {
		write(n, strings.ReplaceAll(files[n], "x :=", "y :=")+"tail\n")
		switch {
		case i%5 == 4:
			changes = append(changes, api.ArtGitChange{Path: n, Status: "untracked"})
		case i%2 == 0:
			run("add", "--", n)
			changes = append(changes, api.ArtGitChange{Path: n, Status: "modified", Staged: true})
		default:
			changes = append(changes, api.ArtGitChange{Path: n, Status: "modified"})
		}
	}
	return dir, changes
}

// Clicking any file of the Commit tab's change list opens its diff
// without taking the app down, whatever its lines hold.
func TestArtFileDiffNoCrash(t *testing.T) {
	dir, changes := artFileCrashRepo(t)
	git := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, _ := cmd.Output() // diff --no-index exits 1
		return string(out)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		p := r.URL.Path
		switch {
		case strings.HasSuffix(p, "/git/status"):
			b := "main"
			st := api.ArtGitStatus{IsGitRepo: true, Branch: &b}
			for _, c := range changes {
				if c.Staged {
					st.Staged = append(st.Staged, c)
				} else {
					st.Unstaged = append(st.Unstaged, c)
				}
			}
			json.NewEncoder(w).Encode(st)
		case strings.HasSuffix(p, "/git/log"):
			json.NewEncoder(w).Encode(map[string]any{"commits": []any{}})
		case strings.HasSuffix(p, "/git/diff"):
			q := r.URL.Query()
			path := q.Get("path")
			var d string
			if q.Get("staged") == "true" {
				d = git("diff", "--cached", "--", path)
			} else {
				d = git("diff", "--", path)
				if strings.TrimSpace(d) == "" {
					d = git("diff", "--no-index", "--", "/dev/null", path)
				}
			}
			json.NewEncoder(w).Encode(map[string]string{"diff": d})
		default:
			json.NewEncoder(w).Encode(map[string]any{})
		}
	}))
	defer srv.Close()

	a, _ := liveApp()
	a.client = api.NewClient(srv.URL)
	tt := ui.NewTester(a.View, 1300, 800)
	frames := func(n int) {
		for i := 0; i < n; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	frames(3)
	s := a.artS()
	s.wsID, s.threadID = "w1", a.current
	a.artSetTab(artTabCommit)
	a.artSetOpen(true)
	wait := func(what string, ok func() bool) {
		t.Helper()
		deadline := time.Now().Add(20 * time.Second)
		for !ok() {
			if time.Now().After(deadline) {
				t.Fatalf("timed out: %s", what)
			}
			time.Sleep(5 * time.Millisecond)
			frames(1)
		}
	}
	wait("status", func() bool { return s.gitp.status != nil })
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		for _, ch := range changes {
			ch := ch
			t.Logf("open %s (staged=%v)", ch.Path, ch.Staged)
			s.gitp.selFile, s.gitp.fileFor = &ch, ""
			frames(1)
			wait("diff "+ch.Path, func() bool { return !s.gitp.fileBusy2 })
			if s.gitp.fileDiffErr {
				t.Fatalf("%s: diff failed", ch.Path)
			}
			start := time.Now()
			frames(5)
			if per := time.Since(start) / 5; per > 2*time.Second {
				t.Errorf("%s: a frame of its diff takes %v", ch.Path, per)
			}
			for i := 0; i < 8; i++ {
				tt.Scroll(1100, 400, 200, 400)
				frames(1)
			}
			tt.Press(1000, 300)
			for i := 0; i < 6; i++ {
				tt.Move(1000+float32(i*40), 300+float32(i*30))
				frames(1)
			}
			tt.Release(1240, 480)
			frames(1)
			if s.gitp.selFile == nil {
				t.Fatalf("%s: the diff closed (a recovered panic?)", ch.Path)
			}
			s.gitp.selFile, s.gitp.fileFor = nil, ""
			frames(2)
		}
	}
}

// A diff line shows on one line: what a layout breaks lines at, turns
// the direction by, or cannot draw stands in visibly; a CRLF file's \r
// goes; tabs and ordinary text stay.
func TestArtGSafeLine(t *testing.T) {
	for in, want := range map[string]string{
		"plain\ttab 中文 👍🏽": "plain\ttab 中文 👍🏽",
		"crlf\r":           "crlf",
		"a\rb\fc\x1bd\x7f": "a␍b␌c␛d␡",
		"x y z":            "x�y�z",
		"‮evil‬":           "�evil�",
		"nel\u0085!":       "nel�!",
		"bad\xff\xfe":      "bad��",
	} {
		if got := artGSafeLine(in); got != want {
			t.Errorf("artGSafeLine(%q) = %q, want %q", in, got, want)
		}
	}
}
