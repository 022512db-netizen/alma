package main

import (
	"os"
	"path/filepath"
	"runtime"
)

// alma-screen.exe (cmd/almascreen) goes next to Alma.exe on Windows: the
// Alma Screen service that shows Windows' lock screen and UAC prompts to
// the phone and unlocks it (internal/secdesk). Settings → Remote Access →
// Unlock from phone installs it (elevated) under Program Files; the
// uninstaller removes it.

// ws1Stage builds alma-screen.exe into res (next to Alma.exe) and signs it.
func (p *packer) ws1Stage(res string) error {
	if p.goos != "windows" {
		return nil
	}
	out := filepath.Join(res, "alma-screen.exe")
	if err := os.MkdirAll(res, 0o755); err != nil {
		return err
	}
	logf("Building alma-screen.exe for %s/%s", p.goos, p.goarch)
	env := []string{"GOOS=" + p.goos, "GOARCH=" + p.goarch, "CGO_ENABLED=0", "GOTOOLCHAIN=" + runtime.Version()}
	if err := command(p.wt, env, "go", "build", "-trimpath", "-ldflags=-s -w -H=windowsgui", "-o", out, "./cmd/almascreen"); err != nil {
		return err
	}
	return p.fa6SignServer(out) // fa6_win.go: as the bundled Node
}
