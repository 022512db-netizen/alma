package ghstatus

import "testing"

// G309: the same search for git (the workspace PR routes' push).
func TestG309WinLookGit(t *testing.T) {
	files := map[string]bool{`D:\git\cmd\git.exe`: true, `D:\git\cmd\gh.exe`: true}
	exists := func(p string) bool { return files[p] }
	if p, found, ok := winLook("git", `C:\w`, `C:\a;D:\git\cmd`, true, exists); !ok || !found || p != `D:\git\cmd\git.exe` {
		t.Fatalf("git: %q %v %v", p, found, ok)
	}
	files[`C:\w\git.com`] = true
	if p, _, _ := winLook("git", `C:\w`, `D:\git\cmd`, true, exists); p != `C:\w\git.com` {
		t.Fatalf("cwd first: %q", p)
	}
	if p, found, ok := winLook("git", `C:\w`, `C:\a`, false, exists); !ok || found || p != "" {
		t.Fatalf("none: %q %v %v", p, found, ok)
	}
}
