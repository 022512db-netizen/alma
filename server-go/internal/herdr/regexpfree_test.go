package herdr

import (
	"math/rand"
	"regexp"
	"strings"
	"testing"
)

// The regexps these string scans replaced, to check they give the same
// answers.
var (
	oldExeExt         = regexp.MustCompile(`(?i)\.exe$`)
	oldLabelledClaude = regexp.MustCompile(`^claude:id:(` + jsDotPlus + `)$`)
	oldSessionLabelRe = regexp.MustCompile(`^([a-z-]+):(id|path):(` + jsDotPlus + `)$`)
)

func oldProgramName(p string) string {
	return strings.ToLower(oldExeExt.ReplaceAllString(strings.TrimPrefix(baseName(p), "-"), ""))
}

var regexpFreeSeeds = []string{
	"", "-", "-zsh", "/bin/zsh", `C:\Windows\System32\cmd.exe`, "PWSH.EXE", "node.Exe", "x.exe.exe",
	".exe", "exe", "a.ex", "a.exE", "a\u212aexe", "claude.exe", "/usr/local/bin/claude",
	"claude:id:abc", "claude:id:", "claude:id:a\nb", "claude:id:a\u2028", "claude:path:/x/y.jsonl",
	"pi:id:019a-uuid", "omp:id:x", "omp:path:/a b/c.jsonl", "codex:id:x\r", "Codex:id:x", "co-dex:id:x",
	":id:x", "-:id:x", "pi:ID:x", "pi:idx", "pi::id:x", "pi:id::", "pi:id:\xff\xfe", "pi:id:\xe2\x80",
	"pi:id:\xe2\x80\xa9", "pi:id:a\xe2\x80\xa8b", "pi:path:", "claude:id:claude:id:x", "a:b:id:x",
}

func randomLabel(r *rand.Rand) string {
	parts := []string{"claude", "pi", "omp", "codex", "a-b", "A", "", "-", ":", "id", "path", "ID", "x", "/p/q.jsonl",
		"\n", "\r", "\u2028", "\u2029", "\xff", "\xe2\x80", "é", ".exe", ".EXE", ".eXe", "\\", "/", " ", "\x00"}
	var b strings.Builder
	for n := r.Intn(8); n >= 0; n-- {
		b.WriteString(parts[r.Intn(len(parts))])
	}
	return b.String()
}

func checkRegexpFree(t *testing.T, s string) {
	t.Helper()
	if got, want := programName(s), oldProgramName(s); got != want {
		t.Fatalf("programName(%q) = %q, regexp %q", s, got, want)
	}
	agent, kind, value, ok := splitSessionLabel(s)
	m := oldSessionLabelRe.FindStringSubmatch(s)
	if ok != (m != nil) || ok && (agent != m[1] || kind != m[2] || value != m[3]) {
		t.Fatalf("splitSessionLabel(%q) = %q %q %q %v, regexp %q", s, agent, kind, value, ok, m)
	}
	id, ok := labelledClaudeMatch(s)
	m = oldLabelledClaude.FindStringSubmatch(s)
	if ok != (m != nil) || ok && id != m[1] {
		t.Fatalf("labelledClaudeMatch(%q) = %q %v, regexp %q", s, id, ok, m)
	}
}

func TestRegexpFreeMatchesRegexps(t *testing.T) {
	for _, s := range regexpFreeSeeds {
		checkRegexpFree(t, s)
	}
	r := rand.New(rand.NewSource(1))
	for range 200_000 {
		checkRegexpFree(t, randomLabel(r))
	}
}

func FuzzRegexpFree(f *testing.F) {
	for _, s := range regexpFreeSeeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) { checkRegexpFree(t, s) })
}
