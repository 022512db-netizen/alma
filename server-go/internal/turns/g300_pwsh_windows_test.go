//go:build windows

package turns

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// G300: libuv's search_path for a bare name, over empty stand-in files in a
// temp dir (nothing is run).
func TestG300LibuvSearchPath(t *testing.T) {
	base := t.TempDir()
	mk := func(p string) string {
		p = filepath.Join(base, p)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	ws, a, b, c := filepath.Join(base, "ws"), filepath.Join(base, "a"), filepath.Join(base, "b"), filepath.Join(base, "c")
	for _, d := range []string{ws, a, b, c, filepath.Join(a, "dir.exe")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	path := ";" + a + `\;"` + b + `";;` + c
	want := mk(`b\tool.exe`)
	if got := libuvSearchPath("tool.exe", ws, path); got != want {
		t.Fatalf("quoted slice: %q, want %q", got, want)
	}
	if got := libuvSearchPath("dir.exe", ws, path); got != "" {
		t.Fatalf("a directory: %q", got)
	}
	mk(`c\tool.com`)
	want = mk(`a\tool.exe`)
	if got := libuvSearchPath("tool", ws, path); got != want {
		t.Fatalf("dir order before .com: %q, want %q", got, want)
	}
	want = mk(`ws\tool.exe`)
	if got := libuvSearchPath("tool.exe", ws, path); got != want {
		t.Fatalf("cwd first: %q, want %q", got, want)
	}
	if got := libuvSearchPath("nope.exe", ws, path); got != "" {
		t.Fatalf("missing: %q", got)
	}
	if got := libuvEnvPath([]string{"ALMA=1", "Path=x", "PATH=y"}); got != "x" {
		t.Fatalf("find_path %q", got)
	}
	sp := bashSpawn{file: "tool.exe", cwd: ws, env: []string{"Path=" + path}}
	if got := bashAppPath(sp); got != want {
		t.Fatalf("bashAppPath %q", got)
	}
	if got := bashAppPath(bashSpawn{file: want}); got != "" {
		t.Fatalf("a whole path is exec's: %q", got)
	}

	// The bare powershell.exe Node falls back to is Go's when found.
	ps := mk(`ps\powershell.exe`)
	env := map[string]string{}
	for _, k := range libuvRequiredVars {
		env[k] = "x"
	}
	env["PATH"] = filepath.Dir(ps)
	cfg := &nodebridge.TurnNativeBash{Shell: "powershell.exe", ShellArgs: []string{"-Command"}, ShellType: "powershell", Env: env}
	if !bashWinCertain(cfg, ws, "Get-ChildItem") {
		t.Fatal("bare powershell.exe on PATH")
	}
	if got := bashAppPath(newBashSpawn(cfg, ws, "x", nil)); got != ps {
		t.Fatalf("spawn path %q", got)
	}
	env["NoDefaultCurrentDirectoryInExePath"] = "1"
	if bashWinCertain(cfg, ws, "x") {
		t.Fatal("NoDefaultCurrentDirectoryInExePath goes to Node")
	}
	delete(env, "NoDefaultCurrentDirectoryInExePath")
	cfg.ShellType = "bash"
	if bashWinCertain(cfg, ws, "x") {
		t.Fatal("a bare bash")
	}
	cfg.ShellType = "powershell"
	env["PATH"] = a
	if bashWinCertain(cfg, ws, "x") {
		t.Fatal("not found")
	}
}
