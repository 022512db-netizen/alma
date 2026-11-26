package main

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func almaRepo(t *testing.T) string {
	t.Helper()
	repo, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repo, "scripts", "build-server.ts")); err != nil {
		t.Skip("not in the Alma repo")
	}
	return repo
}

// TestServerWorkersCoverWhatTheServerLoads: every worker file electron/
// starts from beside the server bundle must be one build-server.ts writes
// (scripts/server-workers.ts) and the packager copies. 0.4.956–0.4.1190
// shipped lib/ with server.mjs only, and local embeddings logged "Worker
// unavailable (Cannot find module …/lib/embedding.worker.js)" and loaded
// models on the main thread; the presentation, Whisper and JPEG workers were
// never built for the server at all.
func TestServerWorkersCoverWhatTheServerLoads(t *testing.T) {
	repo := almaRepo(t)
	workers := (&packer{repo: repo}).serverWorkers()
	for _, want := range defaultServerWorkers {
		if !slices.Contains(workers, want) {
			t.Errorf("workers read from scripts/server-workers.ts lack %s: %v", want, workers)
		}
	}
	for _, name := range workers {
		if !slices.Contains(defaultServerWorkers, name) {
			t.Errorf("defaultServerWorkers lacks %s, which scripts/server-workers.ts lists", name)
		}
		entry := filepath.Join(repo, "electron", "workers", strings.TrimSuffix(name, ".js")+".ts")
		if _, err := os.Stat(entry); err != nil {
			t.Errorf("build-server.ts builds %s from %s, which is missing: %v", name, entry, err)
		}
	}

	spawned := serverSpawnedWorkers(t, repo)
	if len(spawned) == 0 {
		t.Fatal("found no worker started in electron/: the scan is broken")
	}
	for name, srcs := range spawned {
		if !slices.Contains(workers, name) {
			t.Errorf("%s start %s, which build-server.ts does not write (the server would fail with \"Cannot find module …/%s\"): %v", strings.Join(srcs, ", "), name, name, workers)
		}
	}

	// Every worker source is built: one nobody starts is dead code to delete.
	sources, _ := filepath.Glob(filepath.Join(repo, "electron", "workers", "*.worker.ts"))
	for _, src := range sources {
		name := strings.TrimSuffix(filepath.Base(src), ".ts") + ".js"
		if !slices.Contains(workers, name) {
			t.Errorf("electron/workers/%s is not in scripts/server-workers.ts", filepath.Base(src))
		}
	}

	// The packaged app's --self-test checks the same list.
	selftest, err := os.ReadFile(filepath.Join(repo, "desktop-native", "selftest.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range workers {
		if !strings.Contains(string(selftest), `"`+name+`"`) {
			t.Errorf("desktop-native/selftest.go selfTestWorkerBundles lacks %s", name)
		}
	}
}

var (
	workerFileLiteral = regexp.MustCompile(`['"\x60]([A-Za-z0-9_]+\.worker\.(?:js|mjs|cjs))['"\x60]`)
	newWorkerCall     = regexp.MustCompile(`\bnew\s+Worker\s*\(`)
)

// serverSpawnedWorkers maps each worker file electron/'s non-test sources
// name as a string literal to the files naming it. A source that calls
// new Worker( without naming a *.worker.js file is reported too, so a worker
// started another way cannot slip past the scan.
func serverSpawnedWorkers(t *testing.T, repo string) map[string][]string {
	t.Helper()
	found := map[string][]string{}
	err := filepath.WalkDir(filepath.Join(repo, "electron"), func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		name := d.Name()
		if !strings.HasSuffix(name, ".ts") || strings.HasSuffix(name, ".d.ts") || strings.Contains(name, ".test.") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(repo, path)
		src := string(b)
		refs := workerFileLiteral.FindAllStringSubmatch(src, -1)
		for _, m := range refs {
			if !slices.Contains(found[m[1]], rel) {
				found[m[1]] = append(found[m[1]], rel)
			}
		}
		if newWorkerCall.MatchString(src) && len(refs) == 0 {
			t.Errorf("%s calls new Worker( without naming a *.worker.js file beside the bundle; name it so build-server.ts can be checked to build it", rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// TestStageServerWorkers copies each worker beside lib/server.mjs and
// refuses a build that lacks one.
func TestStageServerWorkers(t *testing.T) {
	repo := t.TempDir()
	os.MkdirAll(filepath.Join(repo, "scripts"), 0o755)
	os.MkdirAll(filepath.Join(repo, "bin"), 0o755)
	list := "{ outfile: 'bin/messageScan.worker.js', external: [] },\n{ outfile: 'bin/embedding.worker.js', external: [] },\n"
	os.WriteFile(filepath.Join(repo, "scripts", "server-workers.ts"), []byte(list), 0o644)
	os.WriteFile(filepath.Join(repo, "bin", "server.mjs"), []byte("// server"), 0o644)
	os.WriteFile(filepath.Join(repo, "bin", "messageScan.worker.js"), []byte("// scan"), 0o644)
	p := &packer{repo: repo}

	lib := filepath.Join(t.TempDir(), "lib")
	err := p.stageServerWorkers(lib)
	if err == nil || !strings.Contains(err.Error(), "embedding.worker.js") {
		t.Fatalf("a build without embedding.worker.js staged: err = %v", err)
	}

	os.WriteFile(filepath.Join(repo, "bin", "embedding.worker.js"), []byte("// embed"), 0o644)
	if err := p.stageServerWorkers(lib); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"messageScan.worker.js": "// scan", "embedding.worker.js": "// embed"} {
		b, err := os.ReadFile(filepath.Join(lib, name))
		if err != nil || string(b) != want {
			t.Errorf("lib/%s = %q, %v; want %q", name, b, err, want)
		}
	}
}
