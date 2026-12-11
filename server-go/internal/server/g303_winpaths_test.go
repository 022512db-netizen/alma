package server

import (
	"context"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodechild"
)

// G303: the Chrome extension's source and the computer-use helper's path
// are Go's on Windows too, from fake installs in a temp dir (empty files:
// nothing here is ever run).
func TestG303ExtensionAndHelperPaths(t *testing.T) {
	t.Setenv("ALMA_NODE_WIN_PATHS", "")
	t.Setenv("ALMA_NODE_GEN_LAZY_CHROME", "")
	t.Setenv("ALMA_NODE_GEN_LAZY_CU", "")
	t.Setenv("ALMA_NODE_IDLE_CUDAEMON", "")
	root := t.TempDir()
	script := filepath.Join(root, "app", "server", "server.mjs")
	touch(t, script)
	res := filepath.Join(root, "app", "resources")
	touch(t, filepath.Join(res, "bun", "bun.exe")) // the resources dir exists
	app := filepath.Join(root, "ap")
	env := "ALMA_APP_PATH=" + app
	if runtime.GOOS == "windows" {
		env = "alma_app_path=" + app // read case-insensitively there
	}
	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true}), nodeScript: script, nodeEnv: []string{env}}
	if runtime.GOOS != "windows" {
		s.nodeEnv = append(s.nodeEnv, "ALMA_RESOURCES_PATH="+res)
	}

	// No extension anywhere: the first candidate.
	if got, ok := s.idleExtensionSource(); !ok || got != filepath.Join(res, "chrome-extension") {
		t.Fatalf("extension %q %v", got, ok)
	}
	dev := filepath.Join(app, "electron", "chrome-extension")
	touch(t, filepath.Join(dev, "manifest.json"))
	if got, ok := s.idleExtensionSource(); !ok || got != dev {
		t.Fatalf("dev extension %q %v", got, ok)
	}

	if hp, ok := s.helperPathCandidates(); !ok || hp != nil {
		t.Fatalf("helper %v %v", hp, ok)
	}
	d, err := s.computerUseDaemon(context.Background(), true)
	if err != nil || d.HelperPath != nil || jsonx.MarshalString(d.Error) != `{"code":"helper_missing","message":"`+cuHelperMissing+`"}` {
		t.Fatalf("missing: %+v %v", d, err)
	}
	fake := filepath.Join(root, "fakecu.exe")
	touch(t, fake)
	key := "ALMA_TEST_COMPUTER_USE_HELPER="
	if runtime.GOOS == "windows" {
		key = "Alma_Test_Computer_Use_Helper="
	}
	s.nodeEnv = append(s.nodeEnv, key+fake)
	if hp, ok := s.helperPathCandidates(); !ok || hp == nil || *hp != fake {
		t.Fatalf("test helper %v %v", hp, ok)
	}
	if runtime.GOOS == "windows" {
		if _, ok := s.idleCUEnsure(); ok {
			t.Fatal("a helper on Windows: the daemon is Node's")
		}
		t.Setenv("ALMA_NODE_WIN_PATHS", "1")
		if _, ok := s.idleExtensionSource(); ok {
			t.Fatal("kill switch")
		}
	}
}
