package acpsession

import (
	"encoding/json"
	"os"
	"testing"
)

// The fixture is acpStartupErrorText and remoteAcpExitHint run by tsx
// (acp-startup-error.ts, acp-remote-launch.ts).
func TestG279c2fStartupText(t *testing.T) {
	b, err := os.ReadFile("testdata/g279c2f_startup.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx struct {
		Out   [][2]string `json:"out"`
		Hints [][2]any    `json:"hints"`
	}
	if err := json.Unmarshal(b, &fx); err != nil {
		t.Fatal(err)
	}
	if len(fx.Out) < 9 || len(fx.Hints) != 4 {
		t.Fatalf("fixture: %d %d", len(fx.Out), len(fx.Hints))
	}
	for i, c := range fx.Out {
		if got := StartupErrorText(c[0]); got != c[1] {
			t.Errorf("case %d: got %q, Node %q", i, got, c[1])
		}
	}
	for _, h := range fx.Hints {
		code := int(h[0].(float64))
		if got := RemoteExitHint(code, "claude-code-acp", "me@box.invalid"); got != h[1].(string) {
			t.Errorf("hint %d: got %q, Node %q", code, got, h[1])
		}
	}
}
