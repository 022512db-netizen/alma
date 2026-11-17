package acpsession

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func fakeHost(t *testing.T, env map[string]string) Host {
	t.Helper()
	return Host{GOOS: runtime.GOOS, Home: t.TempDir(), Getenv: func(k string) string { return env[k] }, Environ: func() []string {
		var out []string
		for k, v := range env {
			out = append(out, k+"="+v)
		}
		return out
	}}
}

func writeExe(t *testing.T, file string, content []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, content, 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestAgyLaunch(t *testing.T) {
	for _, c := range []struct {
		cmd  string
		args []string
		want bool
	}{
		{"/usr/local/bin/agy-acp", nil, true},
		{`C:\Users\me\AppData\Roaming\npm\agy-acp.cmd`, nil, true},
		{"npx", []string{"-y", "agy-acp"}, true},
		{"npx", []string{"-y", "agy-acp@0.5.2"}, true},
		{"npx", []string{"-y", "@google/gemini-cli", "--experimental-acp"}, false},
		{"/usr/local/bin/codex-acp", nil, false},
	} {
		if IsAgyAcpLaunch(c.cmd, c.args) != c.want {
			t.Fatal(c)
		}
	}
	h := fakeHost(t, nil)
	tmp := t.TempDir()
	shim, real := filepath.Join(tmp, "ide", "bin"), filepath.Join(tmp, "real")
	writeExe(t, filepath.Join(shim, "agy"), []byte("#!/usr/bin/env bash\nexec open -a Antigravity \"$@\"\n"))
	writeExe(t, filepath.Join(real, "agy"), []byte{0xcf, 0xfa, 0xed, 0xfe, 0, 0})
	d := h.delim()
	got := h.AgyLaunchOverrides(strings.Join([]string{shim, real, "/usr/bin"}, d), map[string]string{})
	if strings.Join([]string{real, "/usr/bin"}, d) != got[h.pathEnvKey()] || got["AGY_BIN"] != "" {
		t.Fatal(got)
	}
	if got := h.AgyLaunchOverrides(real+d+"/usr/bin", map[string]string{}); len(got) != 0 {
		t.Fatal(got)
	}
	if got := h.AgyLaunchOverrides(shim, map[string]string{"AGY_BIN": filepath.Join(real, "agy")}); len(got) != 0 {
		t.Fatal(got)
	}
	writeExe(t, h.DefaultAgyBinaryPath(), []byte{0})
	if got := h.AgyLaunchOverrides(shim, map[string]string{}); !reflect.DeepEqual(got, map[string]string{"AGY_BIN": h.DefaultAgyBinaryPath()}) {
		t.Fatal(got)
	}
	if a := BuiltinAcpAgents["agy-acp"]; a.PackageName != "agy-acp" || a.BinName != "agy-acp" || len(a.DefaultArgs) != 0 {
		t.Fatal(a)
	}
	if !strings.Contains(AcpInstallHint("agy-acp"), "npm install -g agy-acp") || AcpInstallHint("zz") != `Install the "zz" CLI and ensure it is on your PATH` {
		t.Fatal("hint")
	}
}

func TestResolveAcpLaunch(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX PATH shapes")
	}
	bin := t.TempDir()
	npmBin := filepath.Join(t.TempDir(), "npm", "bin")
	writeExe(t, filepath.Join(bin, "codex-acp"), []byte("#!/bin/sh\n"))
	writeExe(t, filepath.Join(npmBin, "codex-acp"), []byte("#!/bin/sh\n"))
	writeExe(t, filepath.Join(bin, "claude-code-acp"), []byte("#!/bin/sh\n")) // Zed's, must not shadow the fork
	h := fakeHost(t, map[string]string{"PATH": bin + ":" + npmBin})
	ClearAcpProbeCaches()
	t.Cleanup(ClearAcpProbeCaches)

	if got := h.ResolveAcpLaunch("/opt/x/agent", []string{"--a"}); !reflect.DeepEqual(got, ResolvedAcpLaunch{SpawnableCommand{"/opt/x/agent", []string{"--a"}}, "local", "absolute-path"}) {
		t.Fatal(got)
	}
	if got := h.ResolveAcpLaunch("codex-acp", nil); got.Command != filepath.Join(npmBin, "codex-acp") || got.Source != "path" {
		t.Fatal("npm-managed path preferred:", got)
	}
	if got := h.ResolveAcpLaunch("claude-code-acp", nil); !reflect.DeepEqual(got, ResolvedAcpLaunch{SpawnableCommand{"npx", []string{"-y", "acp-extension-claude"}}, "npx", "npx:acp-extension-claude"}) {
		t.Fatal(got)
	}
	if got := h.ResolveAcpLaunch("gemini", nil); !reflect.DeepEqual(got.Args, []string{"-y", "@google/gemini-cli", "--experimental-acp"}) {
		t.Fatal(got)
	}
	if got := h.ResolveAcpLaunch("gemini", []string{"--acp"}); !reflect.DeepEqual(got.Args, []string{"-y", "@google/gemini-cli", "--acp"}) {
		t.Fatal(got)
	}
	if got := h.ResolveAcpLaunch("mystery", nil); got.Command != "mystery" || got.Source != "unresolved" {
		t.Fatal(got)
	}
	// Probes are cached: a binary installed later isn't seen until cleared.
	writeExe(t, filepath.Join(bin, "late-agent"), []byte("#!/bin/sh\n"))
	h.ResolveAcpLaunch("later", nil)
	writeExe(t, filepath.Join(bin, "later"), []byte("#!/bin/sh\n"))
	if got := h.ResolveAcpLaunch("later", nil); got.Source != "unresolved" {
		t.Fatal("cache", got)
	}
	ClearAcpProbeCaches()
	if got := h.ResolveAcpLaunch("later", nil); got.Source != "path" {
		t.Fatal(got)
	}
	if AcpInitTimeoutMs("npx") != 90_000 || AcpInitTimeoutMs("local") != 15_000 {
		t.Fatal("timeouts")
	}
}

func TestBuildAcpEnv(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX PATH shapes")
	}
	env := map[string]string{"PATH": "/usr/bin", "CLAUDECODE": "1", "ANTHROPIC_API_KEY": "stray"}
	h := fakeHost(t, env)
	os.MkdirAll(filepath.Join(h.Home, ".local", "bin"), 0o755)
	os.MkdirAll(filepath.Join(h.Home, ".bun", "bin"), 0o755)
	tok, none := "tok", (*string)(nil)
	got := h.BuildAcpEnv("npx", map[string]*string{"ANTHROPIC_AUTH_TOKEN": &tok, "OPENAI_API_KEY": none}, []string{"-y", "acp-extension-claude"})
	cache := filepath.Join(h.Home, ".alma", "npm-cache")
	var dirs []string
	for _, d := range h.acpExtraPathDirs() {
		if fileExists(d) {
			dirs = append(dirs, d)
		}
	}
	want := map[string]string{
		"PATH":             strings.Join(append(dirs, "/usr/bin"), ":"),
		"npm_config_cache": cache, "NPM_CONFIG_CACHE": cache,
		"CLAUDECODE": "", "ANTHROPIC_API_KEY": "", "ANTHROPIC_AUTH_TOKEN": "tok",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%v", got)
	}
	key := "own"
	got = h.BuildAcpEnv("/x/codex-acp", map[string]*string{"ANTHROPIC_AUTH_TOKEN": &tok, "ANTHROPIC_API_KEY": &key}, nil)
	if got["ANTHROPIC_API_KEY"] != "own" || got["npm_config_cache"] != "" {
		t.Fatal(got)
	}
	// A PATH already holding a dir doesn't get it twice.
	env["PATH"] = filepath.Join(h.Home, ".bun", "bin") + ":/usr/bin"
	if _, v := h.AugmentedAcpPath(); strings.Count(v, filepath.Join(h.Home, ".bun", "bin")) != 1 || !strings.HasPrefix(v, filepath.Join(h.Home, ".local", "bin")+":") {
		t.Fatal(v)
	}
}

func TestResolveSpawnableWindows(t *testing.T) {
	h := Host{GOOS: "windows", Getenv: func(string) string { return "" }}
	if got := h.ResolveSpawnable(`C:\npm\agent.cmd`, []string{"a"}); !reflect.DeepEqual(got, SpawnableCommand{"cmd.exe", []string{"/d", "/s", "/c", `C:\npm\agent.cmd`, "a"}}) {
		t.Fatal(got)
	}
	if got := h.ResolveSpawnable("/c/Users/me/x.exe", nil); got.Command != `C:\Users\me\x.exe` {
		t.Fatal(got)
	}
	if got := h.Msys2PathToWindows("/e/A_software/./b/../c"); got != `E:\A_software\c` {
		t.Fatal(got)
	}
	if got := h.ResolveSpawnable("npx", []string{"-y"}); got.Command != "npx" {
		t.Fatal(got)
	}
	if got := (Host{GOOS: "linux"}).ResolveSpawnable("x.cmd", nil); got.Command != "x.cmd" || got.Args == nil {
		t.Fatal(got)
	}
	if !IsNpxCommand(`C:\Program Files\nodejs\npx.cmd`) || !IsNpxCommand(" npx ") || IsNpxCommand("npm") {
		t.Fatal("npx")
	}
}

// Codex's npx fallback runs the maintained adapter at its latest release:
// a bare spec kept running the deprecated @zed-industries/codex-acp 0.16.0
// out of a stale npx cache, which exits on reasoning effort "max".
func TestResolveAcpLaunchCodexNpxLatest(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX PATH shapes")
	}
	h := fakeHost(t, map[string]string{"PATH": t.TempDir()})
	ClearAcpProbeCaches()
	t.Cleanup(ClearAcpProbeCaches)
	want := ResolvedAcpLaunch{SpawnableCommand{"npx", []string{"-y", "@agentclientprotocol/codex-acp@latest"}}, "npx", "npx:@agentclientprotocol/codex-acp"}
	if got := h.ResolveAcpLaunch("codex-acp", nil); !reflect.DeepEqual(got, want) {
		t.Fatal(got)
	}
	if hint := BuiltinAcpAgents["codex-acp"].InstallHint; hint != "npm install -g @agentclientprotocol/codex-acp" {
		t.Fatal(hint)
	}
}
