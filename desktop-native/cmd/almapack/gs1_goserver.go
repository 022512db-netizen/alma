package main

import (
	"flag"
	"os"
	"path/filepath"
)

// The Go server (server-go's cmd/alma-server) is packaged as
// alma-server/go/alma-server[.exe]. The app starts it in front of the
// bundled Node, which it runs as its child (internal/sidecar
// resolveBundle; ALMA_GO_SERVER=0 at run time starts Node alone). It is
// pure Go (SQLite through a WebAssembly build), so it cross-compiles with
// CGO_ENABLED=0 for every target. macOS signs it with the other code among
// the resources (mygo signNestedCode); Windows signs it as the bundled Node.

// gs1Opts are the gs1 flags.
type gs1Opts struct {
	goServer bool
}

// gs1Flags registers the gs1 flags (before flag.Parse).
func (p *packer) gs1Flags() {
	flag.BoolVar(&p.gs1.goServer, "go-server", os.Getenv("ALMA_PACK_GO_SERVER") != "0", "package server-go's alma-server in front of the bundled Node (default on; ALMA_PACK_GO_SERVER=0 turns it off)")
}

// gs1Rel is the Go server of a target, relative to the resources.
func gs1Rel(goos string) string {
	if goos == "windows" {
		return "alma-server/go/alma-server.exe"
	}
	return "alma-server/go/alma-server"
}

// gs1Stage builds the Go server for the target into res (the target's
// resources directory) and signs it on Windows.
func (p *packer) gs1Stage(res string) error {
	if !p.gs1.goServer {
		return nil
	}
	src := filepath.Join(p.repo, "server-go")
	out := filepath.Join(res, filepath.FromSlash(gs1Rel(p.goos)))
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	logf("Building the Go server for %s/%s", p.goos, p.goarch)
	env := []string{"GOOS=" + p.goos, "GOARCH=" + p.goarch, "CGO_ENABLED=0"}
	if err := command(src, env, "go", "build", "-trimpath", "-ldflags=-s -w", "-o", out, "./cmd/alma-server"); err != nil {
		return err
	}
	return p.fa6SignServer(out) // fa6_win.go: as the bundled Node
}
