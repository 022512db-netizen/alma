package server

// G22: resolveBunPath (electron/bunPath.ts) in Go while the lazy Node child
// is idle, for GET /api/bun/status and Go's own Bun executions.

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
)

// bunPath is bun.Sandbox.BunPath: Go's resolveBunPath while Node is idle
// (kill switch ALMA_NODE_GEN_LAZY_BUN=1), else Node's.
func (s *Server) bunPath(ctx context.Context) (string, error) {
	if s.idleFor("BUN") {
		if p, getenv, ok := s.nodePathsOS(); ok { // G295: Windows too
			return resolveBunPath(p.ResourcesPath, p.AppPath, getenv("ALMA_TEST_BUN_PATH"), darwinMajor()), nil
		}
	}
	return s.Bridge.BunPath(ctx)
}

// nodePlatformArch is `${process.platform}-${process.arch}`.
func nodePlatformArch() string {
	plat := runtime.GOOS
	if plat == "windows" {
		plat = "win32"
	}
	arch := runtime.GOARCH
	switch arch {
	case "amd64":
		arch = "x64"
	case "386":
		arch = "ia32"
	}
	return plat + "-" + arch
}

// resolveBunPath is electron/bunPath.ts: "" where Bun does not run (macOS
// before 13, Darwin 22), the contract runs' ALMA_TEST_BUN_PATH, the
// bundled resources/bun/bun, then the dev vendor folders under the app path.
func resolveBunPath(resources, appPath, testPath string, darwin int) string {
	if runtime.GOOS == "darwin" && darwin > 0 && darwin < 22 {
		return ""
	}
	name := "bun"
	if runtime.GOOS == "windows" {
		name = "bun.exe"
	}
	exists := func(p string) bool { _, err := os.Stat(p); return err == nil }
	if testPath != "" {
		if exists(testPath) {
			return testPath
		}
		return ""
	}
	cands := []string{}
	if resources != "" {
		cands = append(cands, filepath.Join(resources, "bun", name))
	}
	pa := nodePlatformArch()
	cands = append(cands, filepath.Join(appPath, "vendor", "bun", pa, name), filepath.Join(appPath, "..", "vendor", "bun", pa, name))
	for _, c := range cands {
		if exists(c) {
			return c
		}
	}
	return ""
}
