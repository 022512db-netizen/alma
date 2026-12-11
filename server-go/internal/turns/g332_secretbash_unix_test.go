//go:build !windows

package turns

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

// A Go turn's Bash gets the env secrets and its output masked, streamed
// output included (shellManager's buildShellSpawn and redactChunk).
func TestG332NativeBashSecrets(t *testing.T) {
	tr, b, _ := newBashTestTurn(t)
	tr.p.NativeTools.Bash.Secrets = g332Secrets()
	v, err := runNative(t, tr, "Bash", bashIn("command", `echo "$GH_TOKEN|$NOENV_TOKEN|$CI"; echo plain-made-up-2 >&2`, "description", "d"))
	if err != nil {
		t.Fatal(err)
	}
	o := v.(*jsjson.Object)
	if o.GetString("stdout") != "[REDACTED:GH_TOKEN]||[REDACTED:CI]\n" || o.GetString("stderr") != "[REDACTED:NOENV_TOKEN]\n" {
		t.Fatalf("result %s", jsjson.MarshalString(o))
	}
	for _, r := range b.opsOf("stream") {
		if strings.Contains(r.Stdout+r.Stderr, "made-up") {
			t.Fatalf("streamed a value: %+v", r)
		}
	}
}
