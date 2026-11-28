package terminal

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func TestCwdWithin(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	for _, c := range []struct {
		raw  any
		want string
	}{
		{sub, sub},
		{sub + "/", sub},
		{root, root},
		{nil, root},
		{"", root},
		{"sub", root},
		{other, root},
		{filepath.Join(root, "..", filepath.Base(other)), root},
		{filepath.Join(root, "gone"), root},
		{42, root},
	} {
		if got := cwdWithin(root, c.raw); got != c.want {
			t.Errorf("cwdWithin(%v) = %q, want %q", c.raw, got, c.want)
		}
	}
}

// TestWithPWD: a terminal opened in a subfolder gets that PWD, as node-pty's
// Unix spawn sets env.PWD = cwd (added when the env had none); the rest of
// the env stays in its order.
func TestWithPWD(t *testing.T) {
	env := []string{"A=1", "PWD=/w", "TERM=xterm-256color"}
	got := withPWD(env, "/w/sub")
	if runtime.GOOS == "windows" {
		if !slices.Equal(got, env) {
			t.Fatalf("windows env changed: %q", got)
		}
		return
	}
	if want := []string{"A=1", "PWD=/w/sub", "TERM=xterm-256color"}; !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	if env[1] != "PWD=/w" {
		t.Fatalf("the spec's env was changed in place: %q", env)
	}
	if got, want := withPWD([]string{"A=1"}, "/w/sub"), []string{"A=1", "PWD=/w/sub"}; !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	if got := withPWD(nil, "/w/sub"); got != nil {
		t.Fatalf("an inherited env became %q", got)
	}
}
