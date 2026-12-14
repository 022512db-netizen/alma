package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// whisperAddFast (Discord: tangcuyu): the AVX2 build joins the prebuilt
// one, and the package's entry picks between them.
func TestWhisperAddFastKeepsThePrebuiltForOtherCPUs(t *testing.T) {
	nm := t.TempDir()
	dir := filepath.Join(nm, "@fugood", "node-whisper-linux-x64")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"@fugood/node-whisper-linux-x64","version":"1.1.3","main":"index.node"}`), 0o644)
	os.WriteFile(filepath.Join(dir, "index.node"), []byte("prebuilt"), 0o755)
	bin := filepath.Join(t.TempDir(), "fast.node")
	os.WriteFile(bin, []byte("avx2"), 0o644)

	// Not set, or another target: nothing changes.
	t.Setenv("ALMA_WHISPER_BINARY", "")
	p := &packer{goos: "linux", goarch: "amd64"}
	if err := p.whisperAddFast(nm); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ALMA_WHISPER_BINARY", bin)
	if err := (&packer{goos: "linux", goarch: "arm64"}).whisperAddFast(nm); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "index.node")); string(b) != "prebuilt" {
		t.Fatalf("index.node = %q", b)
	}

	if err := p.whisperAddFast(nm); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"index-generic.node": "prebuilt", "index-avx2.node": "avx2"} {
		if b, _ := os.ReadFile(filepath.Join(dir, name)); string(b) != want {
			t.Fatalf("%s = %q, want %q", name, b, want)
		}
	}
	var pj map[string]any
	b, _ := os.ReadFile(filepath.Join(dir, "package.json"))
	json.Unmarshal(b, &pj)
	if pj["main"] != "select.js" || pj["version"] != "1.1.3" {
		t.Fatalf("package.json %s", b)
	}
	// A second run would lose the prebuilt build: it refuses.
	if err := p.whisperAddFast(nm); err == nil {
		t.Fatal("ran twice")
	}

	// select.js picks by /proc/cpuinfo's flags (where there is one), and
	// ALMA_WHISPER_GENERIC=1 forces the prebuilt.
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node")
	}
	js := `const M = require('module'); const orig = M._load;
M._load = function (r, ...a) { if (r.endsWith('.node')) return r; return orig.call(this, r, ...a); };
const fs = require('fs'); const rf = fs.readFileSync;
fs.readFileSync = (p, ...a) => p === '/proc/cpuinfo' ? process.env.CPUINFO : rf(p, ...a);
console.log(require(process.argv[1]));`
	for _, c := range []struct{ info, generic, want string }{
		{"flags : fpu sse2 avx avx2 fma f16c bmi2", "", "./index-avx2.node"},
		{"flags : fpu sse2 avx fma f16c", "", "./index-generic.node"},
		{"flags : fpu sse2 avx2x fma f16c", "", "./index-generic.node"},
		{"flags : fpu sse2 avx avx2 fma f16c", "1", "./index-generic.node"},
	} {
		cmd := exec.Command(node, "-e", js, filepath.Join(dir, "select.js"))
		cmd.Env = append(os.Environ(), "CPUINFO="+c.info, "ALMA_WHISPER_GENERIC="+c.generic)
		out, err := cmd.CombinedOutput()
		if err != nil || string(out) != c.want+"\n" {
			t.Fatalf("%q generic=%q: %s %v, want %s", c.info, c.generic, out, err, c.want)
		}
	}
}

func TestWhisperVulkanPkgAndPruning(t *testing.T) {
	for _, tc := range []struct {
		goos, goarch, want string
	}{
		{"windows", "amd64", "@fugood/node-whisper-win32-x64-vulkan"},
		{"windows", "arm64", "@fugood/node-whisper-win32-arm64-vulkan"},
		{"darwin", "arm64", ""},
		{"darwin", "amd64", ""},
		{"linux", "amd64", ""},
		{"linux", "arm64", ""},
	} {
		if got := (&packer{goos: tc.goos, goarch: tc.goarch}).whisperVulkanPkg(); got != tc.want {
			t.Errorf("whisperVulkanPkg(%s/%s) = %q, want %q", tc.goos, tc.goarch, got, tc.want)
		}
	}

	makeNM := func(t *testing.T, pkgs ...string) string {
		t.Helper()
		nm := t.TempDir()
		for _, pkg := range pkgs {
			dir := filepath.Join(nm, "@fugood", pkg)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "index.node"), []byte(pkg), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return nm
	}

	// Windows keeps both CPU and Vulkan builds, while dropping CUDA and WASM.
	winNM := makeNM(t, "node-whisper-win32-x64", "node-whisper-win32-x64-vulkan", "node-whisper-win32-x64-cuda", "node-whisper-wasm")
	pruneWhisperVariants(winNM, "windows")
	for _, kept := range []string{"node-whisper-win32-x64", "node-whisper-win32-x64-vulkan"} {
		if !exists(filepath.Join(winNM, "@fugood", kept, "index.node")) {
			t.Errorf("windows pruned %s", kept)
		}
	}
	for _, gone := range []string{"node-whisper-win32-x64-cuda", "node-whisper-wasm"} {
		if exists(filepath.Join(winNM, "@fugood", gone)) {
			t.Errorf("windows kept %s", gone)
		}
	}

	// Linux drops Vulkan, CUDA, and WASM while keeping the default CPU build.
	linuxNM := makeNM(t, "node-whisper-linux-x64", "node-whisper-linux-x64-vulkan", "node-whisper-linux-x64-cuda", "node-whisper-wasm")
	pruneWhisperVariants(linuxNM, "linux")
	if !exists(filepath.Join(linuxNM, "@fugood", "node-whisper-linux-x64", "index.node")) {
		t.Errorf("linux pruned default build")
	}
	for _, gone := range []string{"node-whisper-linux-x64-vulkan", "node-whisper-linux-x64-cuda", "node-whisper-wasm"} {
		if exists(filepath.Join(linuxNM, "@fugood", gone)) {
			t.Errorf("linux kept %s", gone)
		}
	}

	// macOS drops WASM while keeping the Metal-enabled default build.
	macNM := makeNM(t, "node-whisper-darwin-arm64", "node-whisper-wasm")
	pruneWhisperVariants(macNM, "darwin")
	if !exists(filepath.Join(macNM, "@fugood", "node-whisper-darwin-arm64", "index.node")) {
		t.Errorf("darwin pruned default build")
	}
	if exists(filepath.Join(macNM, "@fugood", "node-whisper-wasm")) {
		t.Errorf("darwin kept node-whisper-wasm")
	}
}
