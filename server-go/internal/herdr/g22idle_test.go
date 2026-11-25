package herdr

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestG22IdleOffline(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("named pipes: Node answers")
	}
	// A short HOME: a socket path past sun_path's 104 bytes fails otherwise.
	home, err := os.MkdirTemp("/tmp", "g22h")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	env := map[string]string{"PATH": filepath.Join(home, "bin")}
	e := IdleEnv{Env: func(k string) string { return env[k] }, Home: home, Host: "h"}
	reason, ping, ok := idleOffline(e, runtime.GOOS)
	if !ok {
		t.Fatal("an empty home should be offline")
	}
	if !strings.HasPrefix(reason, "No herdr socket at ~") {
		t.Fatalf("reason %q", reason)
	}
	if !strings.Contains(ping, "ENOENT") {
		t.Fatalf("ping %q", ping)
	}
	// Any trace of herdr leaves it to Node.
	for _, p := range []string{
		filepath.Join(home, ".local", "bin", "herdr-core"),
		filepath.Join(home, ".local", "state", "herdr-core"),
		filepath.Join(home, "bin", "herdr-core"),
	} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, _, ok := idleOffline(e, runtime.GOOS); ok {
			t.Fatalf("%s present: still offline", p)
		}
		os.Remove(p)
	}
	env["ALMA_HERDR_SESSION"] = "x"
	if _, _, ok := idleOffline(e, runtime.GOOS); ok {
		t.Fatal("ALMA_HERDR_SESSION: should defer")
	}
	delete(env, "ALMA_HERDR_SESSION")
	if _, _, ok := idleOffline(e, "windows"); ok {
		t.Fatal("windows: should defer")
	}
}
