package bots

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBotMemoryFiles(t *testing.T) {
	dir := t.TempDir()
	r := &Registry{configDir: dir}
	alma := &BotProfile{ID: DefaultBotID, IsDefault: true}
	bot := &BotProfile{ID: "bot_x", Slug: "x"}
	if got := r.MemoryDir(alma); got != dir {
		t.Fatalf("default dir %q", got)
	}
	bdir := filepath.Join(dir, "bots", "bot_x")
	if got := r.MemoryDir(bot); got != bdir {
		t.Fatalf("bot dir %q", got)
	}
	mem, err := r.ReadMemory(bot)
	if err != nil || mem.Memory != "" || len(mem.Notes) != 0 || len(mem.People) != 0 || mem.MemoryPath != filepath.Join(bdir, "MEMORY.md") {
		t.Fatalf("empty memory: %+v %v", mem, err)
	}
	if err := r.WriteMemory(bot, "# Long term\nThe owner likes Kyoto in autumn.\n"); err != nil {
		t.Fatal(err)
	}
	write := func(p, s string) {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(bdir, "memory", "2026-12-19.md"), "booked the Kyoto ryokan\n")
	write(filepath.Join(bdir, "memory", "2026-12-20.md"), "nothing much\n")
	write(filepath.Join(bdir, "memory", "notes.md"), "not a daily note")
	write(filepath.Join(bdir, "people", "alice.md"), "Alice runs the Kyoto trip\n")
	write(filepath.Join(dir, "MEMORY.md"), "alma's own: Kyoto is Alma's\n")

	mem, _ = r.ReadMemory(bot)
	if !strings.Contains(mem.Memory, "Kyoto in autumn") || len(mem.Notes) != 2 || mem.Notes[0].Date != "2026-12-20" || len(mem.People) != 1 || mem.People[0].Name != "alice" {
		t.Fatalf("memory: %+v", mem)
	}
	if c, ok, err := r.ReadNote(bot, "2026-12-19"); err != nil || !ok || !strings.Contains(c, "ryokan") {
		t.Fatalf("note: %q %v %v", c, ok, err)
	}
	if _, ok, _ := r.ReadNote(bot, "2026-01-01"); ok {
		t.Fatal("missing note found")
	}
	if _, _, err := r.ReadNote(bot, "../../MEMORY"); err == nil {
		t.Fatal("bad date accepted")
	}
	hits := r.SearchMemoryFiles(bot, "kyoto", 20)
	if len(hits) != 3 {
		t.Fatalf("hits %+v", hits)
	}
	for _, h := range hits {
		if !strings.HasPrefix(h.Path, bdir) || h.Source != "file" || h.Line == 0 {
			t.Fatalf("hit outside the bot's folder: %+v", h)
		}
	}
	if hits := r.SearchMemoryFiles(bot, "kyoto ryokan", 20); len(hits) != 1 || hits[0].Line != 1 {
		t.Fatalf("all words: %+v", hits)
	}
	if hits := r.SearchMemoryFiles(bot, "ryokan zebra", 20); len(hits) != 1 {
		t.Fatalf("any word fallback: %+v", hits)
	}
	if hits := r.SearchMemoryFiles(alma, "kyoto", 20); len(hits) != 1 || !strings.Contains(hits[0].Text, "alma's own") {
		t.Fatalf("alma hits: %+v", hits)
	}
}

func TestRoutineBelongsTo(t *testing.T) {
	alma := &BotProfile{ID: DefaultBotID, IsDefault: true}
	bot := &BotProfile{ID: "bot_x", Slug: "x"}
	for _, c := range []struct {
		payload map[string]any
		alma    bool
		bot     bool
	}{
		{map[string]any{}, true, false},
		{map[string]any{"botId": "alma"}, true, false},
		{map[string]any{"botId": "bot_x"}, false, true},
		{map[string]any{"botId": "x"}, false, true},
		{map[string]any{"botId": "bot_y"}, false, false},
	} {
		if RoutineBelongsTo(alma, c.payload) != c.alma || RoutineBelongsTo(bot, c.payload) != c.bot {
			t.Errorf("%v", c.payload)
		}
	}
}
