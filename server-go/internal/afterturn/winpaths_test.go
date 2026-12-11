package afterturn

import (
	"runtime"
	"testing"
)

// G304: end resources under path.win32 (pure string work, so every OS runs
// it). Expected values are Node 22's path.win32.join and resolve.
func TestG304WinPaths(t *testing.T) {
	for _, c := range [][3]string{
		{`C:\Users\t`, "/a/b.md", `C:\Users\t\a\b.md`},
		{`C:\Users\t`, "", `C:\Users\t`},
		{`C:\Users\t\`, "/", `C:\Users\t\`},
		{`\\srv\share\h`, "/x/../y/", `\\srv\share\h\y\`},
		{`C:\`, "/../a", `C:\a`},
	} {
		if got, ok := winJoinNormalize(c[0], c[1]); !ok || got != c[2] {
			t.Errorf("join(%q, %q) = %q %v, want %q", c[0], c[1], got, ok, c[2])
		}
	}
	const home = `C:\Users\t`
	for _, c := range [][3]string{
		{"~/a/b.md", `C:\w`, `C:\Users\t\a\b.md`},
		{"~", "", home},
		{"src/a.md", `C:\w`, `C:\w\src\a.md`},
		{`\x\y.md`, `C:\w`, `C:\x\y.md`},
		{"c:z.md", `C:\w`, `c:\w\z.md`},
		{`..\..\..\q`, `\\srv\share\w`, `\\srv\share\q`},
		{"D:/abs.md", `C:\w`, "D:/abs.md"}, // probably absolute: as written
		{"rel.md", "", "rel.md"},           // no workspace: skipped later
	} {
		if got, ok := winResolveCandidate(c[0], home, c[1]); !ok || got != c[2] {
			t.Errorf("candidate(%q, %q) = %q %v, want %q", c[0], c[1], got, ok, c[2])
		}
	}
	if _, ok := winResolveCandidate("D:x.md", home, `C:\w`); ok {
		t.Error("another drive's cwd")
	}

	if runtime.GOOS != "windows" {
		return
	}
	t.Setenv("ALMA_NODE_WIN_END_RESOURCES", "")
	t.Setenv("USERPROFILE", home)
	for ws, want := range map[string]bool{"": true, `C:\w`: true, `\\srv\share`: true, `\w`: false, "w": false, "C:w": false} {
		if winEndResourcesOK(ws) != want {
			t.Errorf("ok(%q) = %v", ws, !want)
		}
	}
	t.Setenv("USERPROFILE", "")
	if winEndResourcesOK(`C:\w`) {
		t.Error("no home")
	}
	t.Setenv("USERPROFILE", home)
	t.Setenv("ALMA_NODE_WIN_END_RESOURCES", "1")
	if winEndResourcesOK(`C:\w`) {
		t.Error("kill switch")
	}
}
