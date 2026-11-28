package terminal

import (
	"os"
	"path/filepath"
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
