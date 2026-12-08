package herdr

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// g57Home is an empty HOME with the environment the golden's Node had.
func g57Home(t *testing.T) IdleEnv {
	t.Helper()
	// A short HOME: a socket path past sun_path's 104 bytes fails otherwise.
	root, err := os.MkdirTemp("/tmp", "g57h")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	home := filepath.Join(root, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"HOME": home, "PATH": filepath.Join(home, "bin")}
	return IdleEnv{Env: func(k string) string { return env[k] }, Home: home, Host: "h"}
}

func g57Service(t *testing.T, e IdleEnv, idle *bool) *Service {
	return &Service{DataDir: t.TempDir(), Idle: func(context.Context) (IdleEnv, bool) { return e, *idle }}
}

// TestG57IdleEventsGolden: what Go sends on connect is what Node's
// serveEvents sends (electron/herdr/g57ws.golden.test.ts).
func TestG57IdleEventsGolden(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("named pipes: Node answers")
	}
	raw, err := os.ReadFile("testdata/g57ws-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonx.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	cases, _ := doc.([]any)
	goldenRaw, err := os.ReadFile("testdata/g57ws-golden.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	golden := strings.Split(strings.TrimSuffix(string(goldenRaw), "\n"), "\n")
	if len(golden) != len(cases) {
		t.Fatalf("golden has %d lines, cases %d", len(golden), len(cases))
	}
	e := g57Home(t)
	idle := true
	for i, c := range cases {
		o, _ := jsonx.AsObject(c)
		name, _ := o.Val("name").(string)
		s := g57Service(t, e, &idle)
		files, _ := jsonx.AsObject(o.Val("files"))
		if err := os.MkdirAll(s.dir(), 0o755); err != nil {
			t.Fatal(err)
		}
		for _, f := range files.Keys() {
			body, _ := files.Val(f).(string)
			if err := os.WriteFile(filepath.Join(s.dir(), f), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		msgs, ok := s.IdleEvents(context.Background(), false)
		if !ok {
			t.Fatalf("%s: left to Node", name)
		}
		out := make([]any, len(msgs))
		for j, m := range msgs {
			out[j] = m
		}
		line := jsonx.NewObject()
		line.Set("name", name)
		line.Set("out", out)
		want := golden[i]
		if runtime.GOOS != "darwin" {
			// The golden was written on a Mac: herdr's socket paths differ.
			reason, _ := msgs[0].Val("reason").(string)
			want = regexp.MustCompile(`"reason":"No herdr socket at [^"]*"`).ReplaceAllString(want, `"reason":`+jsonx.MarshalString(reason))
		}
		if got := jsonx.MarshalString(line); got != want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, want)
		}
		if _, err := os.Stat(filepath.Join(s.dir(), "phone-seen")); err == nil {
			t.Errorf("%s: the desktop marked the phone seen", name)
		}
	}
}

func TestG57IdleEventsLeftToNode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("named pipes: Node answers")
	}
	e := g57Home(t)
	idle := true
	s := g57Service(t, e, &idle)
	if _, ok := s.IdleEvents(context.Background(), false); !ok {
		t.Fatal("an empty home should be served")
	}
	// Node up.
	idle = false
	if _, ok := s.IdleEvents(context.Background(), false); ok {
		t.Fatal("Node up: served")
	}
	idle = true
	// herdr Core installed.
	bin := filepath.Join(e.Home, ".local", "bin", "herdr-core")
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.IdleEvents(context.Background(), false); ok {
		t.Fatal("herdr Core installed: served")
	}
	os.Remove(bin)
	// Files Node reads its own way.
	for name, body := range map[string]string{
		"archived-tabs.json": `{"chats": {"a": 1}}`,
		"pinned-tabs.json":   `["\ud800"]`,
	} {
		s := g57Service(t, e, &idle)
		os.MkdirAll(s.dir(), 0o755)
		if err := os.WriteFile(filepath.Join(s.dir(), name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, ok := s.IdleEvents(context.Background(), false); ok {
			t.Fatalf("%s %s: served", name, body)
		}
	}
	if _, ok := (&Service{DataDir: t.TempDir()}).IdleEvents(context.Background(), false); ok {
		t.Fatal("no Idle: served")
	}
}

func TestG57MarksPhoneSeen(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("named pipes: Node answers")
	}
	e := g57Home(t)
	idle := true
	s := g57Service(t, e, &idle)
	if _, ok := s.IdleEvents(context.Background(), true); !ok {
		t.Fatal("left to Node")
	}
	b, err := os.ReadFile(filepath.Join(s.dir(), "phone-seen"))
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z$`).Match(b) {
		t.Fatalf("phone-seen %q", b)
	}
	// Once: a later phone leaves the first date.
	if err := os.WriteFile(filepath.Join(s.dir(), "phone-seen"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	s.IdleEvents(context.Background(), true)
	if b, _ := os.ReadFile(filepath.Join(s.dir(), "phone-seen")); string(b) != "x" {
		t.Fatalf("rewritten: %q", b)
	}
}
