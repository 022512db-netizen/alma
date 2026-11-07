package sidecar

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Gd1DataDir is the folder the backend keeps chat_threads.db in: DataDir,
// else the headless server's userData default (electron/headless/
// electron-shim.ts), which on macOS and Windows is the Electron app's own
// userData, so the settings row is the one Electron used.
func Gd1DataDir() string {
	if d := DataDir(); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "alma")
	case "windows":
		if v := os.Getenv("APPDATA"); v != "" {
			return filepath.Join(v, "alma")
		}
		return filepath.Join(home, "AppData", "Roaming", "alma")
	}
	if x := os.Getenv("XDG_DATA_HOME"); x != "" {
		return filepath.Join(x, "alma")
	}
	return filepath.Join(home, ".local", "share", "alma")
}

// Gd1Node is a Node runtime that can load the backend's better-sqlite3,
// with the script its modules resolve from (createRequire's base).
type Gd1Node struct {
	Name    string
	Require string
	Env     []string
}

// Gd1ResolveNode is the backend's own Node (Resolve): the bundled runtime
// or the development checkout's `node bin/server.mjs`. A launcher without
// a Node and a script (bin/alma-server) has none.
func Gd1ResolveNode() (*Gd1Node, error) {
	l, err := Resolve()
	if err != nil {
		return nil, err
	}
	if len(l.Args) == 0 {
		return nil, errors.New("the Alma backend launcher has no Node runtime")
	}
	script := l.Args[len(l.Args)-1]
	ext := strings.ToLower(filepath.Ext(script))
	if ext != ".mjs" && ext != ".js" && ext != ".cjs" {
		return nil, errors.New("the Alma backend launcher has no Node runtime")
	}
	if abs, err := filepath.Abs(script); err == nil {
		script = abs
	}
	return &Gd1Node{Name: l.Name, Require: script, Env: l.Env}, nil
}
