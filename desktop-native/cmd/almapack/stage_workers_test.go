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

// TestServerWorkersCoverWhatTheServerLoads: every worker file the server
// bundle starts from beside itself must be one build-server.ts writes and
// the packager copies. 0.4.956–0.4.1190 shipped lib/ with server.mjs only,
// and local embeddings logged "Worker unavailable (Cannot find module
// …/lib/embedding.worker.js)" and loaded models on the main thread.
func TestServerWorkersCoverWhatTheServerLoads(t *testing.T) {
	repo := almaRepo(t)
	workers := (&packer{repo: repo}).serverWorkers()
	for _, want := range defaultServerWorkers {
		if !slices.Contains(workers, want) {
			t.Errorf("workers read from build-server.ts lack %s: %v", want, workers)
		}
	}
	ref := regexp.MustCompile(`'([A-Za-z0-9_]+\.worker\.js)'`)
	for _, src := range []string{"electron/local-embedding-service.ts", "electron/server.ts"} {
		b, err := os.ReadFile(filepath.Join(repo, src))
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range ref.FindAllStringSubmatch(string(b), -1) {
			if !slices.Contains(workers, m[1]) {
				t.Errorf("%s starts %s, which build-server.ts does not write (the package would lack it): %v", src, m[1], workers)
			}
		}
	}
}

// TestStageServerWorkers copies each worker beside lib/server.mjs and
// refuses a build that lacks one.
func TestStageServerWorkers(t *testing.T) {
	repo := t.TempDir()
	os.MkdirAll(filepath.Join(repo, "scripts"), 0o755)
	os.MkdirAll(filepath.Join(repo, "bin"), 0o755)
	script := "outfile: path.join(root, 'bin/messageScan.worker.js'),\noutfile: path.join(root, 'bin/embedding.worker.js'),\n"
	os.WriteFile(filepath.Join(repo, "scripts", "build-server.ts"), []byte(script), 0o644)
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
