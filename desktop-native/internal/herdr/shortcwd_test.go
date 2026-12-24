package herdr

import (
	"regexp"
	"testing"
)

func TestShortCwd(t *testing.T) {
	home := regexp.MustCompile(`^/(?:Users|home)/[^/]+(/.*)?$`)
	for _, cwd := range []string{
		"", "/", "/Users", "/Users/", "/Users//x", "/Users/ann", "/Users/ann/", "/Users/ann/src/alma",
		"/home/bo", "/home/bo/x", "/home/", "/homes/bo", "/usr/local", "/opt/Users/ann", `C:\Users\ann\src`,
	} {
		want := cwd
		if m := home.FindStringSubmatch(cwd); m != nil {
			want = "~" + m[1]
		}
		if got := ShortCwd(cwd); got != want {
			t.Errorf("ShortCwd(%q) = %q, want %q", cwd, got, want)
		}
	}
	for cwd, want := range map[string]string{"/root": "~", "/root/x": "~/x", "/rooted": "/rooted"} {
		if got := ShortCwd(cwd); got != want {
			t.Errorf("ShortCwd(%q) = %q, want %q", cwd, got, want)
		}
	}
}
