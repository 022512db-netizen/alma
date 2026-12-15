package sidecar

import (
	"bytes"
	"context"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/daemon"
)

func TestStartWithFallsBackToNodeOnStaleGoServerBinary(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bundleDir := filepath.Join(t.TempDir(), "alma-server")
	if err := os.MkdirAll(filepath.Join(bundleDir, "lib"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bundleDir, "VERSION"), []byte("alma-server 0.4.2755\nnode v24.23.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bundleDir, "lib", "server.mjs"), []byte("// alma-version: 0.4.2755\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	origResolve := resolveLaunch
	t.Cleanup(func() { resolveLaunch = origResolve })

	nodeFallback := &Launch{
		Name:      exe,
		Env:       []string{"SIDECAR_FAKE_SERVER=1", "SIDECAR_FAKE_VERSION=0.4.2755", "SIDECAR_FAKE_EXEC=node-fallback"},
		Bundled:   true,
		BundleDir: bundleDir,
		Source:    "bundle: " + bundleDir,
	}
	resolveLaunch = func() (*Launch, error) {
		return &Launch{
			Name: exe,
			Env: []string{
				"SIDECAR_FAKE_SERVER=1",
				"SIDECAR_FAKE_VERSION=0.4.2755",
				"SIDECAR_FAKE_GO_VERSION=0.4.2705",
				"SIDECAR_FAKE_VERSION_MISMATCH=1",
				"SIDECAR_FAKE_EXEC=stale-go-server",
			},
			Bundled:      true,
			BundleDir:    bundleDir,
			GoServer:     true,
			NodeFallback: nodeFallback,
			Source:       "bundle (Go): " + bundleDir,
		}, nil
	}

	var logs bytes.Buffer
	origLogOut := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(origLogOut) })

	port := freePort(t)
	s, err := StartWith(context.Background(), Options{
		Port:       port,
		AppVersion: "0.4.2755",
		DataDir:    t.TempDir(),
	})
	if err != nil {
		t.Fatalf("StartWith: %v\nlogs:\n%s", err, logs.String())
	}
	defer s.Stop()

	h, ok := ProbeHealth(context.Background(), s.BaseURL)
	if !ok {
		t.Fatalf("ProbeHealth failed after fallback")
	}
	if h.ExecPath != "node-fallback" {
		t.Fatalf("ExecPath = %q, want node-fallback (stale Go binary was not replaced)\nlogs:\n%s", h.ExecPath, logs.String())
	}
	if h.GoVersion != "" || h.VersionMismatch {
		t.Fatalf("expected fallback Node health without stale Go mismatch, got %+v", h)
	}
	logOut := logs.String()
	if !strings.Contains(logOut, "ERROR: Go server binary version \"0.4.2705\" does not match expected version \"0.4.2755\"") {
		t.Fatalf("expected mismatch ERROR in logs, got:\n%s", logOut)
	}
	if !strings.Contains(logOut, "falling back to bundled Node server") {
		t.Fatalf("expected fallback log, got:\n%s", logOut)
	}
}

func TestStartWithKeepsMatchingGoServerBinary(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bundleDir := filepath.Join(t.TempDir(), "alma-server")
	if err := os.MkdirAll(filepath.Join(bundleDir, "lib"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bundleDir, "VERSION"), []byte("alma-server 0.4.2755\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bundleDir, "lib", "server.mjs"), []byte("// alma-version: 0.4.2755\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	origResolve := resolveLaunch
	t.Cleanup(func() { resolveLaunch = origResolve })

	resolveLaunch = func() (*Launch, error) {
		return &Launch{
			Name: exe,
			Env: []string{
				"SIDECAR_FAKE_SERVER=1",
				"SIDECAR_FAKE_VERSION=0.4.2755",
				"SIDECAR_FAKE_GO_VERSION=0.4.2755",
				"SIDECAR_FAKE_EXEC=matching-go-server",
			},
			Bundled:   true,
			BundleDir: bundleDir,
			GoServer:  true,
			NodeFallback: &Launch{
				Name:      exe,
				Env:       []string{"SIDECAR_FAKE_SERVER=1", "SIDECAR_FAKE_EXEC=node-fallback"},
				Bundled:   true,
				BundleDir: bundleDir,
			},
			Source: "bundle (Go): " + bundleDir,
		}, nil
	}

	port := freePort(t)
	s, err := StartWith(context.Background(), Options{
		Port:       port,
		AppVersion: "0.4.2755",
		DataDir:    t.TempDir(),
	})
	if err != nil {
		t.Fatalf("StartWith: %v", err)
	}
	defer s.Stop()

	h, ok := ProbeHealth(context.Background(), s.BaseURL)
	if !ok {
		t.Fatal("ProbeHealth failed")
	}
	if h.ExecPath != "matching-go-server" || h.GoVersion != "0.4.2755" {
		t.Fatalf("unexpected health: %+v", h)
	}
}

func TestFa6DaemonNeedsUpgradeDetectsGoVersionMismatch(t *testing.T) {
	info := daemon.Info{Installed: true, Program: "/app/alma-server/go/alma-server"}
	spec := daemon.Spec{Program: "/app/alma-server/go/alma-server", Env: map[string]string{"ALMA_VERSION": "0.4.2755"}}
	opts := Options{AppVersion: "0.4.2755"}

	if fa6DaemonNeedsUpgrade(HealthInfo{Version: "0.4.2755", GoVersion: "0.4.2755", ExecPath: spec.Program}, info, spec, opts) {
		t.Fatal("matching version and goVersion should not need upgrade")
	}
	if !fa6DaemonNeedsUpgrade(HealthInfo{Version: "0.4.2755", GoVersion: "0.4.2705", ExecPath: spec.Program}, info, spec, opts) {
		t.Fatal("mismatched goVersion must trigger daemon upgrade even when VERSION matches")
	}
	if !fa6DaemonNeedsUpgrade(HealthInfo{Version: "0.4.2755", VersionMismatch: true, ExecPath: spec.Program}, info, spec, opts) {
		t.Fatal("VersionMismatch=true must trigger daemon upgrade")
	}
}
