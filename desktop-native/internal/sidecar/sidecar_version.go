package sidecar

import (
	"context"
	"log"
	"os"
	"strings"
	"time"
)

// resolveLaunch is Resolve; tests override it to exercise bundled Go/Node
// fallback without changing the test binary's location.
var resolveLaunch = Resolve

// fa6StopCurrent stops the running sidecar child without marking s as
// permanently stopping, so verifyServerVersion can swap a stale Go binary
// for its bundled Node fallback on the same port.
func (s *Server) fa6StopCurrent() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cmd == nil || s.cmd.Process == nil {
		return
	}
	s.fa6Stop()
}

// verifyServerVersion checks the newly started server's /api/health metadata
// (and the bundle's VERSION / lib/server.mjs headers) against the expected app
// version. If a partial update left an older stamped go/alma-server binary
// behind (e.g. locked during a Windows NSIS silent update), it logs a clear
// diagnostic error and falls back to the bundle's Node runtime so the app does
// not silently run a stale Go binary.
func (s *Server) verifyServerVersion(ctx context.Context, l *Launch, opts Options, exited <-chan struct{}) (*Launch, <-chan struct{}, error) {
	if l == nil {
		return l, exited, nil
	}
	expected := strings.TrimSpace(opts.AppVersion)
	bundleVer := ""
	scriptVer := ""
	if l.Bundled && l.BundleDir != "" {
		bundleVer = BundleVersion(l.BundleDir)
		scriptVer = ServerScriptVersion(l.BundleDir)
		if expected == "" {
			expected = bundleVer
		}
		if opts.AppVersion != "" && bundleVer != "" && bundleVer != expected {
			log.Printf("backend: ERROR: bundle VERSION %q does not match app version %q (bundle=%q); partial or stale install detected",
				bundleVer, expected, l.BundleDir)
		}
		if expected != "" && scriptVer != "" && scriptVer != expected {
			log.Printf("backend: ERROR: bundle lib/server.mjs version %q does not match expected version %q (bundle=%q); partial or stale install detected",
				scriptVer, expected, l.BundleDir)
		}
	}

	h, ok := ProbeHealth(ctx, s.base())
	if !ok {
		return l, exited, nil
	}

	goMismatch := h.VersionMismatch || (expected != "" && h.GoVersion != "" && h.GoVersion != expected)
	if goMismatch {
		log.Printf("backend: ERROR: Go server binary version %q does not match expected version %q (health version=%q, versionMismatch=%v, binary=%q); partial or stale install detected",
			h.GoVersion, expected, h.Version, h.VersionMismatch, l.Name)
		if l.GoServer && l.NodeFallback != nil && os.Getenv("ALMA_ALLOW_STALE_GO_SERVER") != "1" {
			log.Printf("backend: stopping stale Go server (%q) and falling back to bundled Node server (%s)", h.GoVersion, l.NodeFallback.Source)
			s.fa6StopCurrent()
			fa6WaitFree(s.Port, 3*time.Second)
			nextExited, err := s.fa6Spawn(l.NodeFallback, opts)
			if err != nil {
				return l, exited, err
			}
			if err := s.fa6WaitHealthy(ctx, nextExited); err != nil {
				return l.NodeFallback, nextExited, err
			}
			return l.NodeFallback, nextExited, nil
		}
		return l, exited, nil
	}

	if l.Bundled && l.GoServer && expected != "" && h.GoVersion == "" {
		log.Printf("backend: WARNING: bundled Go server %q did not report goVersion in /api/health (expected %q, health version=%q); binary may be from an older release or an unstamped build",
			l.Name, expected, h.Version)
		return l, exited, nil
	}

	if h.GoVersion != "" {
		log.Printf("backend: alma-server ready on %s (version=%q, goVersion=%q)", s.base(), h.Version, h.GoVersion)
	}
	return l, exited, nil
}
