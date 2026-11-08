package main

import (
	"fmt"
	"os"
	"path/filepath"
)

// The project handoff page: desktop → desktop remote connection opens
// connected.html (the renderer against the other computer's backend) in a
// window of its own. internal/app/handoff_window.go (hoRendererDir) looks
// for it in Resources/renderer on macOS and resources/renderer next to the
// executable elsewhere: <res>/renderer here. The Electron app ships it in
// out/renderer; the native package has no Electron renderer build, so it
// is built alone (pnpm build:connected, vite.connected.config.ts).

const connectedOut = "out/connected"

// connectedDir is the repo's build of the page: out/connected, or an
// Electron renderer build (out/renderer) when the repo predates
// build:connected.
func (p *packer) connectedDir() string {
	for _, d := range []string{connectedOut, "out/renderer"} {
		if exists(filepath.Join(p.repo, filepath.FromSlash(d), "connected.html")) {
			return filepath.Join(p.repo, filepath.FromSlash(d))
		}
	}
	return ""
}

// ensureConnected builds the page when the repo has no build of it (or
// with -rebuild-server, which rebuilds the repo's bundles).
func (p *packer) ensureConnected() error {
	built := exists(filepath.Join(p.repo, filepath.FromSlash(connectedOut), "connected.html"))
	if built && !p.rebuildServer {
		return nil
	}
	if !k2HasScript(p.repo, "build:connected") {
		if p.connectedDir() != "" {
			return nil
		}
		return fmt.Errorf("%s has no build of connected.html (the project handoff page) and no build:connected script", p.repo)
	}
	logf("pnpm build:connected in %s", p.repo)
	if err := command(p.repo, nil, "pnpm", "build:connected"); err != nil {
		return err
	}
	if !exists(filepath.Join(p.repo, filepath.FromSlash(connectedOut), "connected.html")) {
		return fmt.Errorf("pnpm build:connected made no %s/connected.html", connectedOut)
	}
	return nil
}

// stageConnected copies the page and its assets to <res>/renderer. A
// package without it cannot connect to another computer, so its absence
// fails packaging.
func (p *packer) stageConnected(res string) error {
	src := p.connectedDir()
	if src == "" {
		return fmt.Errorf("no connected.html (the project handoff page) in %s/%s: run pnpm build:connected", p.repo, connectedOut)
	}
	dst := filepath.Join(res, "renderer")
	if err := os.RemoveAll(dst); err != nil {
		return err
	}
	if err := copyTree(src, dst); err != nil {
		return fmt.Errorf("staging the project handoff page: %w", err)
	}
	logf("Staged the project handoff page from %s", src)
	return nil
}
