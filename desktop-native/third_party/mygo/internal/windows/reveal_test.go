//go:build windows && (amd64 || arm64)

package windows

import "testing"

func TestSelectArgUsesBackslashes(t *testing.T) {
	for in, want := range map[string]string{
		`C:/Users/x/proj`:         `/select,"C:\Users\x\proj"`,
		`C:/Users/x/proj/`:        `/select,"C:\Users\x\proj"`,
		`C:\Users\x\proj\a/b.txt`: `/select,"C:\Users\x\proj\a\b.txt"`,
		`C:\Users\x\proj`:         `/select,"C:\Users\x\proj"`,
		`\\server/share/dir`:      `/select,"\\server\share\dir"`,
	} {
		if got := selectArg(in); got != want {
			t.Errorf("selectArg(%q) = %q, want %q", in, got, want)
		}
	}
}
