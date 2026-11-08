package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TestRuntimePackagesHaveTransformers: local memory embeddings import
// @huggingface/transformers from the sidecar's lib/node_modules; a package
// without it fails every local embedding with "Cannot find package".
func TestRuntimePackagesHaveTransformers(t *testing.T) {
	if !slices.Contains(defaultRuntimePackages, "@huggingface/transformers") {
		t.Errorf("defaultRuntimePackages lacks @huggingface/transformers: %v", defaultRuntimePackages)
	}
	repo, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repo, "scripts", "build-server-package.ts")); err != nil {
		t.Skip("not in the Alma repo")
	}
	pkgs := (&packer{repo: repo}).runtimePackages()
	for _, want := range []string{"@huggingface/transformers", "better-sqlite3", "sqlite-vec"} {
		if !slices.Contains(pkgs, want) {
			t.Errorf("runtime packages read from build-server-package.ts lack %s: %v", want, pkgs)
		}
	}
}

// TestPruneNodeModulesOnnxruntime keeps only the target's onnxruntime-node
// binaries and drops onnxruntime-web.
func TestPruneNodeModulesOnnxruntime(t *testing.T) {
	nm := t.TempDir()
	var all []string
	for _, pl := range []string{"darwin", "linux", "win32"} {
		for _, a := range []string{"arm64", "x64"} {
			all = append(all, filepath.Join("onnxruntime-node", "bin", "napi-v3", pl, a, "onnxruntime_binding.node"))
		}
	}
	tf := filepath.Join("@huggingface", "transformers", "dist")
	all = append(all, filepath.Join("onnxruntime-web", "dist", "ort.wasm"), filepath.Join("onnxruntime-node", "dist", "index.js"),
		filepath.Join(tf, "transformers.node.mjs"), filepath.Join(tf, "transformers.node.cjs"), filepath.Join(tf, "transformers.node.mjs.map"),
		filepath.Join(tf, "transformers.web.js"), filepath.Join(tf, "transformers.min.js"), filepath.Join(tf, "ort-wasm-simd-threaded.jsep.wasm"))
	for _, rel := range all {
		f := filepath.Join(nm, rel)
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	pruneNodeModules(nm, "darwin", "arm64")
	keep := map[string]bool{
		filepath.Join("onnxruntime-node", "bin", "napi-v3", "darwin", "arm64", "onnxruntime_binding.node"): true,
		filepath.Join("onnxruntime-node", "dist", "index.js"):                                              true,
		filepath.Join(tf, "transformers.node.mjs"):                                                         true,
		filepath.Join(tf, "transformers.node.cjs"):                                                         true,
	}
	for _, rel := range all {
		_, err := os.Stat(filepath.Join(nm, rel))
		if kept := err == nil; kept != keep[rel] {
			t.Errorf("%s: kept %v, want %v", rel, kept, keep[rel])
		}
	}
}
