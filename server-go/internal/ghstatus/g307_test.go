package ghstatus

import "testing"

// G307: libuv's Windows search, with a fake attribute test (pure string
// work, so every OS runs it).
func TestG307WinLookGh(t *testing.T) {
	files := map[string]bool{}
	exists := func(p string) bool { return files[p] }
	look := func(cwd, path string, withCwd bool) (string, bool, bool) {
		return winLookGh(cwd, path, withCwd, exists)
	}
	const path = `C:\a;;D:/b/;\\srv\s\gh`
	if p, found, ok := look(`C:\w`, path, true); !ok || found || p != "" {
		t.Fatalf("none: %q %v %v", p, found, ok)
	}
	files[`\\srv\s\gh\gh.exe`] = true
	if p, found, ok := look(`C:\w`, path, true); !ok || !found || p != `\\srv\s\gh\gh.exe` {
		t.Fatalf("unc: %q %v %v", p, found, ok)
	}
	files[`D:/b/gh.exe`] = true
	files[`D:/b/gh.com`] = true
	if p, _, _ := look(`C:\w`, path, true); p != `D:/b/gh.com` {
		t.Fatalf(".com first: %q", p)
	}
	files[`C:\a\gh`] = true // never tried bare
	if p, _, _ := look(`C:\w`, path, true); p != `D:/b/gh.com` {
		t.Fatalf("bare: %q", p)
	}
	files[`C:\w\gh.exe`] = true
	if p, _, _ := look(`C:\w`, path, true); p != `C:\w\gh.exe` {
		t.Fatalf("cwd first: %q", p)
	}
	if p, _, _ := look(`C:\w`, path, false); p != `D:/b/gh.com` {
		t.Fatalf("NoDefaultCurrentDirectoryInExePath: %q", p)
	}
	if p, _, ok := look(`C:\w`, "", true); !ok || p != `C:\w\gh.exe` {
		t.Fatalf("no PATH: %q %v", p, ok)
	}
	for _, c := range []struct{ cwd, path string }{
		{`C:\w`, `C:\a;rel`},
		{`C:\w`, `C:\a;\x`},
		{`C:\w`, `C:\a;C:x`},
		{`C:\w`, `"C:\a;b";C:\c`},
		{`C:\w`, `C:\a;'C:\b'`},
		{`rel`, `C:\a`},
	} {
		if _, _, ok := look(c.cwd, c.path, true); ok {
			t.Errorf("want defer: cwd %q PATH %q", c.cwd, c.path)
		}
	}
	if _, _, ok := look(`rel`, `C:\a`, false); !ok {
		t.Error("cwd unused: no defer")
	}
}
