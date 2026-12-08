package modelcaps

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
)

func linearExtract(keys []string, id string) string {
	l := jsLower(id)
	best := ""
	bestLen := 0
	for _, k := range keys {
		kl := jsLower(k)
		if len(kl) > bestLen && strings.Contains(l, kl) {
			best, bestLen = k, len(kl)
		}
	}
	return best
}

func TestKnownModelACParity(t *testing.T) {
	keys := []string{
		"",
		"bar",
		"GPT-4",
		"gpt-4",
		"ab",
		"abc",
		"bc",
		"a",
		"c",
		"claude-opus-4-5",
		"openai:gpt-4o",
		"gpt-4o-mini",
		"deepseek-r1",
		"deepseek-r1-0528",
		"模型-v1",
		"模型-v1-pro",
		"xyz",
		"wxy",
	}
	ac := buildKnownModelAC(keys)
	queries := []string{
		"",
		"nope",
		"abcbar",    // equal-length tie at different positions: "bar" (idx 1) must beat "abc" (idx 5)
		"barabc",    // "bar" still wins
		"GPT-4-x",   // case tie: "GPT-4" (idx 2) must beat "gpt-4" (idx 3)
		"wxyz",      // equal-length overlapping: "xyz" (idx 16) beats "wxy" (idx 17)
		"ab",
		"xabcy",
		"gemini-claude-opus-4-5-thinking",
		"proxy/openai:gpt-4o-mini-2024",
		"my-deepseek-r1-0528-turbo",
		"prefix-模型-v1-pro-fast",
		"prefix-模型-v1-lite",
	}
	for _, q := range queries {
		want := linearExtract(keys, q)
		got := ac.match(jsLower(q))
		if got != want {
			t.Errorf("match(%q) = %q, want %q", q, got, want)
		}
	}
}

func TestLazyLoadDBAndInvalidation(t *testing.T) {
	db := openDB(t)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range [][2]string{
		{"claude-opus-4-5", `{"reasoning":true,"vision":true}`},
		{"gpt-4o-mini", `{"streaming":true,"functionCalling":true}`},
		{"bad-json", `{not valid`},
	} {
		if _, err := tx.Exec(`INSERT INTO model_capabilities_cache VALUES (?, ?, '2026-12-08T00:00:00.000Z', '', '')`, r[0], r[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	c := &Catalog{DB: func() *sql.DB { return db }}
	ctx := context.Background()
	c.mu.Lock()
	c.loadDB()
	if !c.hasCache() || len(c.raw) != 3 || c.data != nil {
		c.mu.Unlock()
		t.Fatalf("expected lazy raw map with 3 entries and nil parsed data")
	}
	if got := c.extractKnownModelID("gemini-claude-opus-4-5-thinking"); got != "claude-opus-4-5" {
		c.mu.Unlock()
		t.Fatalf("got %q, want claude-opus-4-5", got)
	}
	// Repeat hits memo.
	if got := c.extractKnownModelID("GEMINI-CLAUDE-OPUS-4-5-THINKING"); got != "claude-opus-4-5" {
		c.mu.Unlock()
		t.Fatalf("memo got %q, want claude-opus-4-5", got)
	}
	// Corrupt entry fails gracefully on lazy parse without breaking other rows.
	if _, ok := c.memo("bad-json"); ok {
		c.mu.Unlock()
		t.Fatalf("expected bad-json to return ok=false")
	}
	c.mu.Unlock()

	// Insert a longer model directly in DB; cached() must invalidate AC/memo.
	if _, err := db.Exec(`INSERT INTO model_capabilities_cache VALUES ('claude-opus-4-5-thinking', '{"reasoning":true}', '2026-12-08T00:00:00.000Z', '', '')`); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.cached(ctx, "claude-opus-4-5-thinking", ""); !ok {
		t.Fatal("expected cached() to load newly inserted row")
	}
	c.mu.Lock()
	got := c.extractKnownModelID("gemini-claude-opus-4-5-thinking-max")
	c.mu.Unlock()
	if got != "claude-opus-4-5-thinking" {
		t.Fatalf("after insert got %q, want claude-opus-4-5-thinking", got)
	}
}

func makeSyntheticCatalogKeys(n int) []string {
	providers := []string{"openai", "anthropic", "google", "deepseek", "openrouter", "together", "fireworks", "groq", "bedrock", "vertex", "privatemode-ai", "huggingface"}
	families := []string{"gpt-4o", "claude-opus-4-5", "claude-sonnet-4-5", "gemini-2.5-pro", "deepseek-r1-0528", "qwen3-235b-a22b", "llama-4-maverick", "mistral-large-2"}
	keys := make([]string, 0, n)
	for i := 0; i < n; i++ {
		p := providers[i%len(providers)]
		f := families[(i/len(providers))%len(families)]
		if i < len(families) {
			keys = append(keys, f)
		} else {
			keys = append(keys, fmt.Sprintf("%s:%s-v%d", p, f, i))
		}
	}
	return keys
}

func BenchmarkExtractKnownModelID_16k(b *testing.B) {
	keys := makeSyntheticCatalogKeys(16655)
	queries := []string{
		"gemini-claude-opus-4-5-thinking",
		"my-proxy/deepseek-r1-0528-turbo",
		"custom-openai/gpt-4o-mini-2024-07-18-fast",
		"completely-unknown-private-model-xyz-999",
		"openrouter-mirror/qwen3-235b-a22b-instruct",
	}
	b.Run("LinearScan", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			_ = linearExtract(keys, queries[i%len(queries)])
		}
	})
	ac := buildKnownModelAC(keys)
	b.Run("AhoCorasick_Uncached", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			_ = ac.match(jsLower(queries[i%len(queries)]))
		}
	})
	c := &Catalog{raw: map[string]string{}, rawKeys: keys, ac: ac}
	for _, q := range queries {
		_ = c.extractKnownModelID(q)
	}
	b.Run("AhoCorasick_MemoHit", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			_ = c.extractKnownModelID(queries[i%len(queries)])
		}
	})
}
