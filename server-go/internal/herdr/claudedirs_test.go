package herdr

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestClaudeDirs(t *testing.T) {
	now := 1_000_000.0
	looks := 0
	running := []string{"/work/.claude-b"}
	var spawned []func()
	c := &ClaudeDirs{
		Home:   "/home/u",
		EnvDir: "/env/claude",
		Processes: func(context.Context) []string {
			looks++
			return running
		},
		Now:   func() float64 { return now },
		Spawn: func(f func()) { spawned = append(spawned, f) },
	}
	home := filepath.Join("/home/u", ".claude")
	join := func(l []string) string { return strings.Join(l, " ") }

	// The lookup that must not wait answers the defaults first and looks
	// in the background.
	if got := join(c.DirsNow()); got != "/env/claude "+home {
		t.Fatalf("first DirsNow %q", got)
	}
	if len(spawned) != 1 || looks != 0 {
		t.Fatalf("spawned %d, looked %d", len(spawned), looks)
	}
	spawned[0]()
	if got := join(c.DirsNow()); got != "/env/claude "+home+" /work/.claude-b" || len(spawned) != 1 {
		t.Fatalf("after the look %q, spawned %d", got, len(spawned))
	}
	// Fresh for half a minute, for both lookups.
	now += 30_000
	if got := join(c.Dirs(context.Background())); got != "/env/claude "+home+" /work/.claude-b" || looks != 1 {
		t.Fatalf("Dirs within half a minute %q, looked %d", got, looks)
	}
	// Stale: DirsNow answers what it has and refreshes once, however often
	// it is asked meanwhile.
	now++
	running = []string{"/work/.claude-c"}
	c.DirsNow()
	if got := join(c.DirsNow()); got != "/env/claude "+home+" /work/.claude-b" || len(spawned) != 2 {
		t.Fatalf("stale DirsNow %q, spawned %d", got, len(spawned))
	}
	spawned[1]()
	if got := join(c.DirsNow()); got != "/env/claude "+home+" /work/.claude-c" {
		t.Fatalf("refreshed %q", got)
	}
	// Stale: Dirs looks before answering.
	now += 30_001
	running = nil
	if got := join(c.Dirs(context.Background())); got != "/env/claude "+home || looks != 3 {
		t.Fatalf("stale Dirs %q, looked %d", got, looks)
	}
}

func TestClaudeDirsMirrorsNode(t *testing.T) {
	src := readNodeSource(t, "index.ts")
	for _, want := range []string{
		"if (!this.claudeDirsCache || now - this.claudeDirsCache.at > 30_000) {",
		"} else if (Date.now() - this.claudeDirsCache.at > 30_000) {",
		"dirs => (this.claudeDirsCache = { at: Date.now(), dirs: claudeConfigDirs(os.homedir(), dirs) }),",
	} {
		if !strings.Contains(src, want) {
			t.Fatalf("index.ts no longer has %q", want)
		}
	}
}
