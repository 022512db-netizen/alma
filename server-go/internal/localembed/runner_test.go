package localembed

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/embedrun"
)

const e5 = "Xenova/multilingual-e5-small"

// place puts embedrun's tiny test model where transformers.js keeps hfID,
// standing in for the downloaded model.
func place(t *testing.T, cache, hfID string) string {
	t.Helper()
	src := filepath.Join("..", "embedrun", "testdata")
	dir := filepath.Join(cache, filepath.FromSlash(hfID))
	for from, to := range map[string]string{
		"tiny.onnx":                     embedrun.ModelFile,
		"tinytok/tokenizer.json":        "tokenizer.json",
		"tinytok/tokenizer_config.json": "tokenizer_config.json",
	} {
		b, err := os.ReadFile(filepath.Join(src, filepath.FromSlash(from)))
		if err != nil {
			t.Fatal(err)
		}
		mkdir(t, filepath.Dir(filepath.Join(dir, to)))
		if err := os.WriteFile(filepath.Join(dir, to), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

type clock struct {
	now   time.Time
	armed []time.Duration
	fire  func()
}

func (c *clock) runner(cache string) *Runner {
	return &Runner{
		CacheDir: cache,
		Now:      func() time.Time { return c.now },
		After: func(d time.Duration, f func()) {
			c.armed = append(c.armed, d)
			c.fire = f
		},
	}
}

func TestRunnerRunsTheDownloadedModel(t *testing.T) {
	t.Setenv("ALMA_NODE_LOCAL_EMBED", "")
	cache := t.TempDir()
	c := &clock{now: time.Unix(1e9, 0)}
	r := c.runner(cache)
	ctx := context.Background()
	if _, err := r.Embed(ctx, "multilingual-e5-small", "hello"); !errors.Is(err, ErrNode) {
		t.Fatal("not downloaded yet: Node downloads it", err)
	}
	if r.Runs(e5) {
		t.Fatal("runs what is not downloaded")
	}
	place(t, cache, e5)
	if !r.Runs("multilingual-e5-small") || r.Runs("") || r.Loaded(e5) {
		t.Fatal("Runs/Loaded before a load")
	}
	// MiniLM (the default) is Go's but not downloaded; BGE is downloaded
	// but Node's.
	place(t, cache, "Xenova/bge-small-en-v1.5")
	for _, m := range []string{"", "all-MiniLM-L6-v2", "Xenova/bge-small-en-v1.5", "../x"} {
		if _, err := r.Embed(ctx, m, "hello"); !errors.Is(err, ErrNode) {
			t.Fatalf("%q: %v", m, err)
		}
	}
	if r.Ready() {
		t.Fatal("ready with nothing loaded")
	}
	for _, m := range []string{"multilingual-e5-small", e5} {
		v, err := r.Embed(ctx, m, "hello world")
		if err != nil || len(v) != 16 {
			t.Fatal(m, v, err)
		}
		var n float64
		for _, x := range v {
			n += float64(x) * float64(x)
		}
		if math.Abs(n-1) > 1e-5 {
			t.Fatal("not normalized", n)
		}
	}
	if !r.Ready() || !r.Loaded("multilingual-e5-small") || len(c.armed) != 1 || c.armed[0] != 3*time.Minute {
		t.Fatal(r.Ready(), c.armed)
	}
	// Used a minute later: the sweep at three minutes keeps it and wakes
	// again when that use expires.
	c.now = c.now.Add(time.Minute)
	if _, err := r.Embed(ctx, e5, "x"); err != nil {
		t.Fatal(err)
	}
	c.now = c.now.Add(2 * time.Minute)
	c.fire()
	if !r.Ready() || len(c.armed) != 2 || c.armed[1] != time.Minute {
		t.Fatal(r.Ready(), c.armed)
	}
	c.now = c.now.Add(time.Minute)
	c.fire()
	if r.Ready() || len(c.armed) != 2 {
		t.Fatal("idle model kept", c.armed)
	}
	t.Setenv("ALMA_NODE_LOCAL_EMBED", "1")
	if _, err := r.Embed(ctx, e5, "x"); !errors.Is(err, ErrNode) || r.Ready() || r.Runs(e5) {
		t.Fatal("kill switch", err)
	}
}

func TestRunnerLeavesWhatItCannotLoadToNode(t *testing.T) {
	t.Setenv("ALMA_NODE_LOCAL_EMBED", "")
	cache := t.TempDir()
	c := &clock{now: time.Unix(1e9, 0)}
	r := c.runner(cache)
	dir := place(t, cache, e5)
	file := filepath.Join(dir, embedrun.ModelFile)
	if err := os.WriteFile(file, []byte("not a model"), 0o644); err != nil {
		t.Fatal(err)
	}
	loads := 0
	r.Load = func(d string) (*embedrun.Model, error) { loads++; return embedrun.Load(d) }
	for range 3 {
		if _, err := r.Embed(context.Background(), e5, "x"); !errors.Is(err, ErrNode) {
			t.Fatal(err)
		}
	}
	if loads != 1 || r.Runs(e5) {
		t.Fatalf("the same broken file read %d times", loads)
	}
	// A new download is tried again.
	place(t, cache, e5)
	if err := os.Chtimes(file, time.Now(), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if !r.Runs(e5) {
		t.Fatal("a new file is tried")
	}
	if _, err := r.Embed(context.Background(), e5, "x"); err != nil || loads != 2 {
		t.Fatal(err, loads)
	}
	r.Release(e5)
	if r.Ready() {
		t.Fatal("released model kept")
	}
	var nilRunner *Runner
	if _, err := nilRunner.Embed(context.Background(), e5, "x"); !errors.Is(err, ErrNode) || nilRunner.Ready() {
		t.Fatal(err)
	}
	nilRunner.Release(e5)
}

// At most two models stay loaded; the least recently used goes.
func TestRunnerEvicts(t *testing.T) {
	t.Setenv("ALMA_NODE_LOCAL_EMBED", "")
	cache := t.TempDir()
	ids := []string{e5, "Xenova/a", "Xenova/b"}
	for _, id := range ids[1:] {
		GoModels[id] = true
	}
	t.Cleanup(func() { delete(GoModels, "Xenova/a"); delete(GoModels, "Xenova/b") })
	c := &clock{now: time.Unix(1e9, 0)}
	r := c.runner(cache)
	for i, id := range ids {
		place(t, cache, id)
		c.now = c.now.Add(time.Second)
		if _, err := r.Embed(context.Background(), id, "x"); err != nil {
			t.Fatal(i, err)
		}
		if i == 1 {
			c.now = c.now.Add(time.Second)
			if _, err := r.Embed(context.Background(), e5, "x"); err != nil {
				t.Fatal(err)
			}
		}
	}
	if len(r.loaded) != 2 || r.loaded[e5] == nil || r.loaded["Xenova/b"] == nil {
		t.Fatal(r.loaded)
	}
}
