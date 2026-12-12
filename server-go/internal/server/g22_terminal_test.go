//go:build !windows

package server

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func g22Env(kv ...string) *orderedEnv {
	e := &orderedEnv{m: map[string]string{}}
	for i := 0; i+1 < len(kv); i += 2 {
		e.set(kv[i], kv[i+1])
	}
	return e
}

func (e *orderedEnv) pairs() string {
	var b []string
	for _, k := range e.keys {
		b = append(b, k+"="+e.m[k])
	}
	return strings.Join(b, " ")
}

// terminalEnv.ts's cases.
func TestG22TerminalEnv(t *testing.T) {
	for _, c := range []struct {
		in   []string
		want string
	}{
		{[]string{"A", "1"}, "A=1 TERM=xterm-256color LANG=en_US.UTF-8"},
		{[]string{"TERM", "dumb", "LANG", "zh_CN"}, "TERM=xterm-256color LANG=zh_CN.UTF-8"},
		{[]string{"LANG", "de_DE.ISO8859-1@euro", "LC_CTYPE", "C"}, "LANG=de_DE.UTF-8 LC_CTYPE=de_DE.UTF-8 TERM=xterm-256color"},
		{[]string{"LANG", "C", "LC_CTYPE", "UTF-8"}, "LANG=C LC_CTYPE=UTF-8 TERM=xterm-256color"},
		{[]string{"LC_ALL", "C", "LANG", "C"}, "LC_ALL=C LANG=C TERM=xterm-256color"},
		{[]string{"LANG", "english"}, "LANG=en_US.UTF-8 TERM=xterm-256color"},
		{[]string{"LANG", "en_GB.utf8"}, "LANG=en_GB.utf8 TERM=xterm-256color"},
	} {
		e := g22Env(c.in...)
		if !terminalEnv(e) || e.pairs() != c.want {
			t.Errorf("%v: %s, want %s", c.in, e.pairs(), c.want)
		}
	}
	if terminalEnv(g22Env("LANG", "fr_FR.x\ny")) {
		t.Error("a LANG with a line break should go to Node")
	}
}

// getPosixShell and resolveTerminalShell (shellDetector.ts).
func TestG22TerminalShell(t *testing.T) {
	if got := posixShell(g22Env("SHELL", " /bin/zsh ")); got != "/bin/zsh" {
		t.Errorf("zsh: %q", got)
	}
	if got := posixShell(g22Env("SHELL", "-bash")); got != "-bash" {
		t.Errorf("-bash: %q", got)
	}
	if got := posixShell(g22Env("SHELL", "/usr/bin/fish")); got == "/usr/bin/fish" {
		t.Errorf("fish kept")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	os.MkdirAll(bin, 0o755)
	os.WriteFile(filepath.Join(bin, "fish"), []byte("#!/bin/sh\n"), 0o755)
	os.WriteFile(filepath.Join(bin, "noexec"), []byte(""), 0o644)
	os.MkdirAll(filepath.Join(bin, "adir"), 0o755)
	e := g22Env("HOME", dir, "PATH", "/nonexistent::"+bin)
	for in, want := range map[string]string{
		"fish":               filepath.Join(bin, "fish"),
		`"fish"`:             filepath.Join(bin, "fish"),
		`'fish"`:             "",
		"~/bin/fish":         filepath.Join(bin, "fish"),
		"~":                  "",
		bin + "/fish":        filepath.Join(bin, "fish"),
		"bin/fish":           "",
		"noexec":             "",
		"adir":               "",
		"missing":            "",
		"  " + bin + "/fish": filepath.Join(bin, "fish"),
	} {
		if got := resolveTerminalShell(e, in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	if got := getTerminalShell(e, "missing", posixShell(e)); got != posixShell(e) {
		t.Errorf("fallback: %q", got)
	}
}

// The child's environment as Node's process.env holds it.
func TestG22NodeProcessEnv(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "dist", "server.mjs")
	os.MkdirAll(filepath.Dir(script), 0o755)
	os.WriteFile(script, []byte("// alma-version: 9.9.9\n"), 0o644)
	os.MkdirAll(filepath.Join(dir, "resources", "web"), 0o755)
	os.WriteFile(filepath.Join(dir, "resources", "web", "index.html"), nil, 0o644)
	s := &Server{nodeScript: script, nodeEnv: []string{"A=1", "ALMA_GO_BRIDGE_SECRET=s", "B=2", "A=3", "ALMA_GO_ROUTES=x", "ALMA_GO_TERMINAL_URL=u", "__CF_USER_TEXT_ENCODING=k"}} // a parent CF set: kept
	e, ok := s.nodeProcessEnv()
	if !ok {
		t.Fatal("not ok")
	}
	real, _ := filepath.EvalSymlinks(dir)
	want := "B=2 A=3 ALMA_GO_ROUTES=x __CF_USER_TEXT_ENCODING=k ALMA_HEADLESS=1 ALMA_VERSION=9.9.9 ALMA_WEB_DIR=" + filepath.Join(real, "resources", "web")
	if e.pairs() != want {
		t.Fatalf("%s\nwant %s", e.pairs(), want)
	}
	os.WriteFile(script, []byte("x\n"), 0o644)
	if _, ok := s.nodeProcessEnv(); ok {
		t.Fatal("a bundle with no version should go to Node")
	}
	s.nodeEnv = append(s.nodeEnv, "ALMA_VERSION=1", "ALMA_WEB_DIR=/w")
	if e, ok := s.nodeProcessEnv(); !ok || e.get("ALMA_VERSION") != "1" || e.get("ALMA_WEB_DIR") != "/w" {
		t.Fatal("set values are kept")
	}
}

func TestFormatCFUserTextEncoding(t *testing.T) {
	for _, c := range []struct {
		file, want string
		ok         bool
	}{
		{"0x19:0x34", "0x1F5:0x19:0x34", true},
		{"0x0:0x64\n", "0x1F5:0x0:0x64", true},
		{"25:52", "0x1F5:0x19:0x34", true},
		{"0x19", "", false},
		{"x:0x34", "", false},
	} {
		got, ok := formatCFUserTextEncoding(501, c.file)
		if got != c.want || ok != c.ok {
			t.Errorf("%q: %q %v", c.file, got, ok)
		}
	}
}

// nodeDeletedEnv is server.ts's top-level deletes: a key Node drops at
// load that Go keeps puts a stray variable in every idle terminal's env.
func TestNodeDeletedEnvMirrors(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "electron", "server.ts"))
	if err != nil {
		t.Skipf("no electron/server.ts: %v", err)
	}
	var want []string
	for _, m := range regexp.MustCompile(`(?m)^delete process\.env\.([A-Za-z_0-9]+);`).FindAllStringSubmatch(string(b), -1) {
		want = append(want, m[1])
	}
	if strings.Join(want, ",") != strings.Join(nodeDeletedEnv, ",") {
		t.Fatalf("server.ts deletes\n%v\nnodeDeletedEnv\n%v", want, nodeDeletedEnv)
	}
}
