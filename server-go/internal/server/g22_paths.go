package server

// G22: paths a lazy Node child would work out from its own location, while
// it is idle. The Chrome extension's bundled folder
// (chromeRelayManager.getBundledExtensionPath, which GET
// /api/chrome-relay/status needs when the stable copy is missing) and the
// Computer Use helper (computerUseManager.ts resolveHelperBinary, for GET
// /api/computer-use/status). Both read the child's resourcesPath, bundle
// folder and app path from s.nodePaths; a Windows server or one whose child
// Go cannot place asks Node, as before. Kill switches
// ALMA_NODE_GEN_LAZY_CHROME=1 and ALMA_NODE_GEN_LAZY_CU=1.

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// existsSync is fs.existsSync: stat follows links, any error is false.
func existsSync(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// idleExtensionSource is getBundledExtensionPath in the headless child,
// where app.isPackaged is false (electron-shim.ts).
func (s *Server) idleExtensionSource() (string, bool) {
	if !s.idleFor("CHROME") {
		return "", false
	}
	p, _, ok := s.nodePathsOS() // G303: Windows too
	if !ok {
		return "", false
	}
	var candidates []string
	if p.ResourcesPath != "" {
		candidates = append(candidates, filepath.Join(p.ResourcesPath, "chrome-extension"))
	}
	candidates = append(candidates,
		filepath.Join(p.AppPath, "electron", "chrome-extension"),
		filepath.Join(p.AppPath, "..", "electron", "chrome-extension"))
	for _, c := range candidates {
		if existsSync(filepath.Join(c, "manifest.json")) {
			return c, true
		}
	}
	return candidates[0], true
}

// chromeExtensionSource is the chrome relay's ExtensionSource.
func (s *Server) chromeExtensionSource(ctx context.Context) (string, error) {
	if p, ok := s.idleExtensionSource(); ok {
		return p, nil
	}
	return s.Bridge.ChromeRelayExtensionSource(ctx)
}

// idleHelperPath is resolveHelperBinary in the headless child.
func (s *Server) idleHelperPath() (*string, bool) {
	if !s.idleFor("CU") {
		return nil, false
	}
	return s.helperPathCandidates()
}

// helperPathCandidates is resolveHelperBinary's search (G24: the recorder
// Go runs asks for it with Node up too).
func (s *Server) helperPathCandidates() (*string, bool) {
	p, getenv, ok := s.nodePathsOS() // G303: Windows too
	if !ok {
		return nil, false
	}
	const tail = "Alma Computer Use.app/Contents/MacOS/AlmaComputerUse"
	var candidates []string
	if v := getenv("ALMA_TEST_COMPUTER_USE_HELPER"); v != "" {
		candidates = append(candidates, v)
	}
	if p.ResourcesPath != "" {
		candidates = append(candidates, filepath.Join(p.ResourcesPath, tail))
	}
	candidates = append(candidates,
		filepath.Join(p.Dirname, "..", "..", "computer-use", tail),
		filepath.Join(p.Dirname, "..", "..", "..", "computer-use", tail),
		filepath.Join(p.AppPath, "computer-use", tail),
		filepath.Join(p.AppPath, "..", "computer-use", tail))
	for _, c := range candidates {
		if existsSync(c) {
			return &c, true
		}
	}
	return nil, true
}

// computerUseDaemon is the driver's Daemon: the helper's path alone (no
// ensure) is Go's, with Node up too (G253, statusHelperPath).
func (s *Server) computerUseDaemon(ctx context.Context, ensure bool) (nodebridge.CUDaemon, error) {
	if !ensure {
		if hp, ok := s.statusHelperPath(); ok {
			return nodebridge.CUDaemon{HelperPath: hp}, nil
		}
	} else if d, ok := s.idleCUEnsure(); ok { // G227
		return d, nil
	}
	return s.Bridge.ComputerUseDaemon(ctx, ensure)
}

// refreshChromeExtension brings the extension's folder up to this Alma once
// the server is up, without waking Node for it: one that is away until an
// extension connects does it then.
func (s *Server) refreshChromeExtension() {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if s.goReady(ctx) == nil {
		s.Chrome.RefreshExtension(ctx)
	}
}
