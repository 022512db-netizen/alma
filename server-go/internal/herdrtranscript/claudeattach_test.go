package herdrtranscript

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// /resume on a session running in the background opens its job in the
// pane, and herdr keeps the session from before /resume: the chat follows
// the job the transcript's last line names, until the talk goes on in the
// pane's own session (Discord: AndyChen1024).
func TestClaudeAttachedFollowsTheOpenedJob(t *testing.T) {
	home := t.TempDir()
	config := filepath.Join(home, ".claude")
	cwd := "/Users/me/proj"
	project := filepath.Join(config, "projects", claudeProjectDir(cwd))
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	old := "11111111-1111-4111-8111-111111111111"
	target := "22222222-2222-4222-8222-222222222222"
	other := "33333333-3333-4333-8333-333333333333"
	write := func(id string, lines ...string) {
		if err := os.WriteFile(filepath.Join(project, id+".jsonl"), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	job := func(short, id string) {
		dir := filepath.Join(config, "jobs", short)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte(`{"sessionId":"`+id+`","name":"fix login","cwd":"`+cwd+`","updatedAt":"2026-12-22T08:00:00.000Z"}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(target, `{"type":"user","message":{"role":"user","content":"fix the login"}}`)
	write(other, `{"type":"user","message":{"role":"user","content":"other"}}`)
	job("a1b2c3d4", target)
	job("e5f6a7b8", other)
	opened := `{"type":"system","subtype":"local_command","content":"<local-command-stdout>Opening \"fix login\", running in the background (a1b2c3d4)</local-command-stdout>","sessionId":"` + old + `"}`
	write(old,
		`{"type":"user","message":{"role":"user","content":"hello"}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"hi"}]}}`,
		`{"type":"user","message":{"role":"user","content":"<command-name>/resume</command-name>"}}`,
		opened,
		`{"type":"continued-in","continuedInSessionId":"`+old+`"}`,
	)
	a := &ClaudeAttached{Home: home}
	if got := a.Session(old, cwd, false); got != target {
		t.Fatalf("attached: got %q, want %q", got, target)
	}
	if got := a.Session(target, cwd, false); got != "" {
		t.Fatalf("the job's own session names another: %q", got)
	}
	// Back in the pane's own session: the talk goes on after the line.
	write(old,
		`{"type":"user","message":{"role":"user","content":"<command-name>/resume</command-name>"}}`,
		opened,
		`{"type":"user","message":{"role":"user","content":"and now?"}}`,
	)
	if got := a.Session(old, cwd, false); got != "" {
		t.Fatalf("back on its own session: got %q", got)
	}
	// A job that is gone, or whose session has no transcript, changes nothing.
	write(old, strings.Replace(opened, "a1b2c3d4", "deadbeef", 1))
	if got := a.Session(old, cwd, false); got != "" {
		t.Fatalf("unknown job: got %q", got)
	}
	if ClaudeAttachedJob(filepath.Join(project, target+".jsonl")) != "" {
		t.Fatal("a plain transcript names a job")
	}
}

const attachOpened = `{"type":"system","subtype":"local_command","content":"<local-command-stdout>Opening \"fix login\", running in the background (%s)</local-command-stdout>"}`

// A computer with many Claude chats, most of them sleeping, reads each
// transcript once, not all of them again every 2 s: the memory held 256 and
// was emptied past that, in the middle of every read (postmortem/407).
func TestClaudeAttachedKeepsManyChats(t *testing.T) {
	home := t.TempDir()
	config := filepath.Join(home, ".claude")
	cwd := "/Users/me/proj"
	project := filepath.Join(config, "projects", claudeProjectDir(cwd))
	jobs := filepath.Join(config, "jobs", "a1b2c3d4")
	for _, d := range []string{project, jobs} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	target := "22222222-2222-4222-8222-222222222222"
	if err := os.WriteFile(filepath.Join(jobs, "state.json"), []byte(`{"sessionId":"`+target+`","cwd":"`+cwd+`"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	opened := fmt.Sprintf(attachOpened, "a1b2c3d4") + "\n"
	said := `{"type":"user","message":{"role":"user","content":"` + strings.Repeat("x", len(opened)-len(`{"type":"user","message":{"role":"user","content":""}}`)-1) + `"}}` + "\n"
	if len(said) != len(opened) {
		t.Fatalf("lengths %d, %d", len(said), len(opened))
	}
	when := time.Now().Add(-time.Hour)
	put := func(id, body string, at time.Time) {
		p := filepath.Join(project, id+".jsonl")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	put(target, said, when)
	id := func(i int) string { return fmt.Sprintf("%08x-1111-4111-8111-111111111111", i) }
	const chats = 1500
	for i := range chats {
		put(id(i), said, when)
	}
	a := &ClaudeAttached{Home: home}
	for i := range chats {
		if got := a.Session(id(i), cwd, i%4 != 0); got != "" {
			t.Fatalf("chat %d: %q", i, got)
		}
	}
	// Other words of the same size and time: only a file read again tells.
	for i := range chats {
		put(id(i), opened, when)
	}
	for i := range chats {
		if got := a.Session(id(i), cwd, i%4 != 0); got != "" {
			t.Fatalf("chat %d was read again though its file is unchanged", i)
		}
	}
	// Changed: seen at once in a running pane, after a while in a sleeping one.
	for i := range 8 {
		put(id(i), opened, when.Add(time.Minute))
	}
	for i := range 8 {
		want := target
		if i%4 != 0 {
			want = ""
		}
		if got := a.Session(id(i), cwd, i%4 != 0); got != want {
			t.Fatalf("chat %d: got %q, want %q", i, got, want)
		}
		if got := a.Session(id(i), cwd, false); got != target {
			t.Fatalf("chat %d awake: got %q", i, got)
		}
	}
}

// Reading only what was written since gives what reading the whole end
// does, whatever the writes are cut into.
func TestClaudeAttachedReadsOnWhatWasWritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.jsonl")
	rnd := rand.New(rand.NewPCG(4, 7))
	line := func() string {
		switch rnd.IntN(8) {
		case 0:
			return `{"type":"user","message":{"role":"user","content":"hi"}}`
		case 1:
			return `{"type":"assistant","message":{"content":"` + strings.Repeat("a", rnd.IntN(40_000)) + `"}}`
		case 2, 3:
			return fmt.Sprintf(attachOpened, fmt.Sprintf("job%05d", rnd.IntN(99999)))
		case 4:
			return `{"type":"system","content":"` + strings.Repeat("s", rnd.IntN(30_000)) + `"}`
		case 5:
			return "" // an empty line
		}
		return `{"type":"file-history-snapshot","messageId":"` + strings.Repeat("m", rnd.IntN(300)) + `"}`
	}
	for round := range 40 {
		var body, rest []byte
		var was attachSeen
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		partial := 0
		for range 60 {
			if len(rest) == 0 {
				for range 1 + rnd.IntN(3) {
					rest = append(rest, line()+"\n"...)
				}
			}
			n := len(rest)
			if rnd.IntN(3) == 0 {
				n = 1 + rnd.IntN(len(rest))
			}
			body, rest = append(body, rest[:n]...), rest[n:]
			if err := os.WriteFile(path, body, 0o644); err != nil {
				t.Fatal(err)
			}
			if body[len(body)-1] != '\n' {
				partial++
			}
			job, upTo, guard, ok := attachedJobNow(path, int64(len(body)), was)
			if !ok {
				t.Fatal("not read")
			}
			if len(body) <= attachTail {
				if want := ClaudeAttachedJob(path); job != want {
					t.Fatalf("round %d at %d bytes: got %q, want %q", round, len(body), job, want)
				}
			}
			was = attachSeen{job: job, upTo: upTo, guard: guard}
		}
		if partial == 0 {
			t.Fatal("no line was cut")
		}
		// Written anew, longer: read whole.
		anew := strings.Repeat(`{"type":"mode","mode":"normal"}`+"\n", len(body)/30+40) + fmt.Sprintf(attachOpened, "anew1234") + "\n"
		if err := os.WriteFile(path, []byte(anew), 0o644); err != nil {
			t.Fatal(err)
		}
		if job, _, _, _ := attachedJobNow(path, int64(len(anew)), was); job != "anew1234" {
			t.Fatalf("written anew: %q", job)
		}
	}
}
