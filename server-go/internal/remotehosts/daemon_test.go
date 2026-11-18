package remotehosts

import (
	"bytes"
	"os"
	"testing"
)

// TestDaemonSourceMatchesNode: the embedded daemon is byte-for-byte
// electron/remote/alma-remote-daemon.mjs, so Go and Node upload the same
// file under the same version.
func TestDaemonSourceMatchesNode(t *testing.T) {
	raw, err := os.ReadFile("../../../electron/remote/alma-remote-daemon.mjs")
	if err != nil {
		t.Skipf("no Node source: %v", err)
	}
	if !bytes.Equal(raw, daemonSource) {
		t.Fatal("server-go/internal/remotehosts/alma-remote-daemon.mjs differs from electron/remote/alma-remote-daemon.mjs: copy it over")
	}
	if len(daemonVersion) != 12 {
		t.Fatalf("version %q", daemonVersion)
	}
}
