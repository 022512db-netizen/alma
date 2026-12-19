package persona

import (
	"path/filepath"
	"strings"
	"testing"
)

// A bot's turn reads its own MEMORY.md and daily notes, never the default
// Alma agent's, and is told where its own are.
func TestBotFileMemory(t *testing.T) {
	cfg := setup(t)
	put(t, filepath.Join(cfg, "MEMORY.md"), "alma's long-term secret")
	put(t, filepath.Join(cfg, "memory", "2026-11-18.md"), "alma's today")
	botDir := filepath.Join(cfg, "bots", "bot_designer")
	r := req
	r.MemoryDir = botDir
	c, err := Load(r)
	if err != nil {
		t.Fatal(err)
	}
	if c.FileMemoryContext != "" {
		t.Fatalf("a bot with no memory yet read some: %q", c.FileMemoryContext)
	}
	put(t, filepath.Join(botDir, "MEMORY.md"), "prefers warm greys")
	put(t, filepath.Join(botDir, "memory", "2026-11-18.md"), "reviewed the icon")
	if c, err = Load(r); err != nil {
		t.Fatal(err)
	}
	got := c.FileMemoryContext
	for _, want := range []string{
		"kept apart from the default Alma agent's",
		"Write to " + botDir + "/memory/2026-11-18.md",
		"update " + botDir + "/MEMORY.md",
		"## Long-term Memory (" + filepath.Join(botDir, "MEMORY.md") + ")\nprefers warm greys",
		"## Today's Notes (2026-11-18)\nreviewed the icon",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %q", want, got)
		}
	}
	if strings.Contains(got, "alma's") {
		t.Fatalf("the default agent's memory leaked into the bot's: %q", got)
	}
	// The default agent still reads its own.
	if c, err = Load(req); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(c.FileMemoryContext, "alma's long-term secret") || strings.Contains(c.FileMemoryContext, "warm greys") {
		t.Fatalf("default agent memory: %q", c.FileMemoryContext)
	}
}
