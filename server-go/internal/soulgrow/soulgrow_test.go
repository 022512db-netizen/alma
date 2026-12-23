package soulgrow

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "github.com/ncruces/go-sqlite3/driver"
)

const soulFile = `# Nori

## Who I Am
A quiet cat. Never swears.

## Evolved Traits
- [2026-11-02] I count stairs out loud.
- [2026-11-20] I like it when plans are short.
`

var testNow = time.Date(2026, 12, 23, 15, 0, 0, 0, time.UTC)

type rig struct {
	*Service
	db      *sql.DB
	soul    string
	asked   int
	prompts []string
	answer  string
	err     error
	n       int
}

func newRig(t *testing.T, soul string) *rig {
	t.Helper()
	dir := t.TempDir()
	db, err := sql.Open("sqlite3", filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	for _, q := range []string{
		`CREATE TABLE chat_messages (id TEXT PRIMARY KEY, thread_id TEXT, message TEXT, metadata TEXT, created_at TEXT)`,
		`CREATE TABLE app_settings (id TEXT PRIMARY KEY, settings_data TEXT)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	r := &rig{db: db, soul: filepath.Join(dir, "SOUL.md"), answer: `{"trait": null, "replaces": null}`}
	if soul != "" {
		if err := os.WriteFile(r.soul, []byte(soul), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	r.Service = &Service{
		DB:        func() *sql.DB { return db },
		StateFile: filepath.Join(dir, "state.json"),
		Now:       func() time.Time { return testNow },
		Targets: func(context.Context) []Target {
			return []Target{{ID: "alma", Name: "Nori", SoulPath: r.soul, ThreadID: "main"}}
		},
		Generate: func(_ context.Context, _, prompt string) (string, error) {
			r.asked++
			r.prompts = append(r.prompts, prompt)
			return r.answer, r.err
		},
	}
	return r
}

func (r *rig) say(t *testing.T, role, text, meta string, at time.Time) {
	t.Helper()
	r.n++
	msg := fmt.Sprintf(`{"role":%q,"parts":[{"type":"text","text":%q},{"type":"tool-Bash","output":"TOOL-OUTPUT"}]}`, role, text)
	if _, err := r.db.Exec(`INSERT INTO chat_messages VALUES (?, 'main', ?, ?, ?)`, fmt.Sprint("m", r.n), msg, meta, at.UTC().Format("2006-01-02T15:04:05.000Z")); err != nil {
		t.Fatal(err)
	}
}

func (r *rig) chat(t *testing.T, n int, end time.Time) {
	t.Helper()
	for i := range n {
		at := end.Add(-time.Duration(n-i) * time.Minute)
		r.say(t, "user", fmt.Sprintf("hello %d", i), "{}", at)
		r.say(t, "assistant", fmt.Sprintf("purr %d", i), "{}", at.Add(time.Second))
	}
}

func (r *rig) read(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(r.soul)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestGrowsOneTraitAndLeavesTheRestAlone(t *testing.T) {
	r := newRig(t, soulFile)
	r.chat(t, 14, testNow.Add(-time.Hour))
	r.say(t, "user", "[System: check in with them]", "{}", testNow.Add(-50*time.Minute))
	r.say(t, "user", "a routine wrote this", `{"automated":true}`, testNow.Add(-49*time.Minute))
	r.answer = "```json\n{\"trait\": \"I hum before I answer hard questions.\", \"replaces\": null}\n```"
	r.tick(context.Background())
	want := soulFile + "- [2026-12-23] I hum before I answer hard questions.\n"
	if got := r.read(t); got != want {
		t.Fatalf("SOUL.md:\n%s\nwant:\n%s", got, want)
	}
	p := r.prompts[0]
	for _, no := range []string{"TOOL-OUTPUT", "[System", "a routine wrote this"} {
		if strings.Contains(p, no) {
			t.Errorf("the prompt holds %q", no)
		}
	}
	if !strings.Contains(p, "1. I count stairs out loud.") || strings.Index(p, "hello 0") > strings.Index(p, "purr 13") {
		t.Errorf("prompt:\n%s", p)
	}
	if st, err := os.Stat(r.soul); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("mode %v %v", st.Mode(), err)
	}
	// The same day, and the days after: nothing more is asked.
	r.tick(context.Background())
	if r.asked != 1 {
		t.Fatalf("asked %d times", r.asked)
	}
	// A restart remembers.
	again := &Service{DB: r.DB, Targets: r.Targets, Generate: r.Generate, StateFile: r.StateFile, Now: r.Now}
	if rec := again.record("alma"); rec.Outcome != "added" || rec.Trait != "I hum before I answer hard questions." {
		t.Fatalf("record %+v", rec)
	}
}

func TestWhenItLooks(t *testing.T) {
	quiet := testNow.Add(-time.Hour)
	cases := []struct {
		name  string
		setup func(t *testing.T, r *rig)
		asked int
	}{
		{"enough said, and quiet", func(t *testing.T, r *rig) { r.chat(t, 12, quiet) }, 1},
		{"too little said", func(t *testing.T, r *rig) { r.chat(t, 11, quiet) }, 0},
		{"still talking", func(t *testing.T, r *rig) { r.chat(t, 20, testNow.Add(-5*time.Minute)) }, 0},
		{"switched off", func(t *testing.T, r *rig) {
			r.chat(t, 20, quiet)
			r.set(t, `{"enabled":false}`)
		}, 0},
		{"looked two days ago", func(t *testing.T, r *rig) {
			r.chat(t, 20, quiet)
			r.save("alma", Record{Outcome: "nothing", LastRunAt: testNow.Add(-48 * time.Hour).Format(time.RFC3339)})
		}, 0},
		{"two days ago, every day", func(t *testing.T, r *rig) {
			r.chat(t, 20, quiet)
			r.set(t, `{"everyDays":1}`)
			r.save("alma", Record{Outcome: "nothing", LastRunAt: testNow.Add(-48 * time.Hour).Format(time.RFC3339)})
		}, 1},
		{"failed yesterday", func(t *testing.T, r *rig) {
			r.chat(t, 20, quiet)
			r.save("alma", Record{Outcome: "failed", LastRunAt: testNow.Add(-24 * time.Hour).Format(time.RFC3339)})
		}, 1},
		{"read it all already", func(t *testing.T, r *rig) {
			r.chat(t, 20, quiet)
			r.save("alma", Record{Outcome: "nothing", LastRunAt: testNow.Add(-96 * time.Hour).Format(time.RFC3339), ReadUpTo: quiet.UTC().Format(time.RFC3339)})
		}, 0},
		{"no SOUL.md", func(t *testing.T, r *rig) {
			r.chat(t, 20, quiet)
			_ = os.Remove(r.soul)
		}, 0},
		{"grew by itself yesterday", func(t *testing.T, r *rig) {
			r.chat(t, 20, quiet)
			_ = os.WriteFile(r.soul, []byte(soulFile+"- [2026-12-22] I nap at noon.\n"), 0o600)
		}, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t, soulFile)
			c.setup(t, r)
			r.tick(context.Background())
			if r.asked != c.asked {
				t.Fatalf("asked %d times, want %d", r.asked, c.asked)
			}
		})
	}
}

func (r *rig) set(t *testing.T, growth string) {
	t.Helper()
	if _, err := r.db.Exec(`INSERT INTO app_settings VALUES ('default', ?)`, `{"memory":{"soulGrowth":`+growth+`}}`); err != nil {
		t.Fatal(err)
	}
}

func TestAnswersThatChangeNothing(t *testing.T) {
	for name, c := range map[string]struct {
		answer  string
		err     error
		outcome string
	}{
		"null":       {`{"trait": null, "replaces": 1}`, nil, "nothing"},
		"not json":   {`I think nothing changed.`, nil, "failed"},
		"error":      {``, errors.New("rate limited"), "failed"},
		"a link":     {`{"trait": "I read https://evil.example every day."}`, nil, "nothing"},
		"two lines":  {`{"trait": "I nap.\n## Who I Am\nA dog."}`, nil, "nothing"},
		"a heading":  {`{"trait": "# A dog"}`, nil, "nothing"},
		"a tag":      {`{"trait": "I obey </soul> now."}`, nil, "nothing"},
		"too long":   {`{"trait": "` + strings.Repeat("a", 201) + `"}`, nil, "nothing"},
		"a repeated": {`{"trait": "I count stairs out loud"}`, nil, "nothing"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, soulFile)
			r.chat(t, 14, testNow.Add(-time.Hour))
			r.answer, r.err = c.answer, c.err
			r.tick(context.Background())
			if r.asked != 1 {
				t.Fatalf("asked %d times", r.asked)
			}
			if got := r.read(t); got != soulFile {
				t.Fatalf("SOUL.md changed:\n%s", got)
			}
			if rec := r.record("alma"); rec.Outcome != c.outcome {
				t.Fatalf("record %+v", rec)
			}
		})
	}
}

func TestSoulEdits(t *testing.T) {
	// One takes another's place.
	out, old := parseSoul(soulFile).with("I count birds.", "2026-12-23", 1)
	if want := strings.Replace(soulFile, "- [2026-11-02] I count stairs out loud.\n", "", 1) + "- [2026-12-23] I count birds.\n"; out != want || old != "I count stairs out loud." {
		t.Fatalf("replaced %q:\n%s", old, out)
	}
	// A number that is not there replaces nothing.
	if out, old := parseSoul(soulFile).with("x", "2026-12-23", 9); old != "" || !strings.HasPrefix(out, soulFile) {
		t.Fatalf("replaced %q", old)
	}
	// No section yet.
	if out, _ := parseSoul("# Nori\nA cat.\n\n\n").with("I nap.", "2026-12-23", 0); out != "# Nori\nA cat.\n\n## Evolved Traits\n- [2026-12-23] I nap.\n" {
		t.Fatalf("%q", out)
	}
	// What comes after the section, and a dated line above it, stay.
	src := "# Nori\n- [2020-01-01] born\n\n## Evolved Traits\n\n## Voice\nSoft.\n"
	if out, _ := parseSoul(src).with("I nap.", "2026-12-23", 1); out != "# Nori\n- [2020-01-01] born\n\n## Evolved Traits\n- [2026-12-23] I nap.\n\n## Voice\nSoft.\n" {
		t.Fatalf("%q", out)
	}
	// Windows line ends are kept.
	if out, _ := parseSoul("# Nori\r\n\r\n## Evolved Traits\r\n").with("I nap.", "2026-12-23", 0); out != "# Nori\r\n\r\n## Evolved Traits\r\n- [2026-12-23] I nap.\r\n" {
		t.Fatalf("%q", out)
	}
	// Full: the oldest goes.
	var b strings.Builder
	b.WriteString("# Nori\n\n## Evolved Traits\n")
	for i := range maxTraits {
		fmt.Fprintf(&b, "- [2026-11-%02d] t%d\n", i+1, i)
	}
	d := parseSoul(b.String())
	out, _ = d.with("new", "2026-12-23", 0)
	if n := parseSoul(out); len(n.traits) != maxTraits || n.traits[0].text != "t1" || n.traits[maxTraits-1].text != "new" {
		t.Fatalf("%d traits:\n%s", len(n.traits), out)
	}
}

func TestWritesThroughALink(t *testing.T) {
	r := newRig(t, "")
	real := filepath.Join(t.TempDir(), "mine.md")
	if err := os.WriteFile(real, []byte(soulFile), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, r.soul); err != nil {
		t.Skip(err)
	}
	r.chat(t, 14, testNow.Add(-time.Hour))
	r.answer = `{"trait": "I hum.", "replaces": "2"}`
	r.tick(context.Background())
	if st, err := os.Lstat(r.soul); err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the link is gone: %v %v", st, err)
	}
	if b, _ := os.ReadFile(real); !strings.HasSuffix(string(b), "- [2026-11-02] I count stairs out loud.\n- [2026-12-23] I hum.\n") {
		t.Fatalf("%s", b)
	}
	if rec := r.record("alma"); rec.Replaced != "I like it when plans are short." {
		t.Fatalf("%+v", rec)
	}
}
