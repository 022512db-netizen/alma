//go:build windows

package turns

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// TestG436BashWinWhy: each refusal of bashWinCertain names its check, over
// empty stand-in files in a temp dir (nothing is run).
func TestG436BashWinWhy(t *testing.T) {
	base := t.TempDir()
	ws := filepath.Join(base, "ws")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{}
	for _, k := range libuvRequiredVars {
		env[k] = "x"
	}
	env["PATH"] = filepath.Join(base, "none")
	exe := filepath.Join(base, "sh.exe")
	cfg := &nodebridge.TurnNativeBash{Shell: exe, ShellType: "bash", Env: env}
	if why := bashWinWhy(cfg, ws, "ls", nil); why != "" {
		t.Fatalf("certain: %q", why)
	}
	cases := []struct {
		name string
		edit func(c *nodebridge.TurnNativeBash) (string, string)
		want string
	}{
		{"bare bash", func(c *nodebridge.TurnNativeBash) (string, string) { c.Shell = "bash"; return ws, "ls" }, "shell not an exe path"},
		{"pwsh not found", func(c *nodebridge.TurnNativeBash) (string, string) {
			c.Shell, c.ShellType = "powershell.exe", "powershell"
			return ws, "ls"
		}, "powershell not on path"},
		{"required var", func(c *nodebridge.TurnNativeBash) (string, string) {
			c.Env = map[string]string{"PATH": "x"}
			return ws, "ls"
		}, "env lacks a required var"},
		{"write on another drive", func(c *nodebridge.TurnNativeBash) (string, string) {
			d := "Q"
			if ws[0] == 'Q' || ws[0] == 'q' {
				d = "R"
			}
			// That drive's current directory is Node's to know.
			return ws, "echo hi > " + d + ":out.txt"
		}, "write target other drive"},
	}
	for _, c := range cases {
		cp := *cfg
		root, cmd := c.edit(&cp)
		if why := bashWinWhy(&cp, root, cmd, nil); why != c.want {
			t.Errorf("%s: %q, want %q", c.name, why, c.want)
		}
		if bashWinCertain(&cp, root, cmd) {
			t.Errorf("%s: certain", c.name)
		}
	}
}
