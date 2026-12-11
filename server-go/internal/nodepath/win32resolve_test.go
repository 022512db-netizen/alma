package nodepath

import "testing"

// Win32Resolve against path.win32.resolve as Node 22 answers it with two
// different cwds (a nil want: the answer moved with the cwd).
func TestWin32Resolve(t *testing.T) {
	sp := func(s string) *string { return &s }
	// Node reads a drive-relative device's cwd from the =C: variable, or
	// takes C:\ when the process cwd is on another drive: Go leaves both.
	perDrive := map[string]bool{"C:": true, "C:x": true, "C:\\w|D:x": true, "\\\\srv\\share\\w|C:x": true}
	for _, c := range []struct {
		args []string
		want *string
	}{
		{[]string{`C:\w`}, sp(`C:\w`)},
		{[]string{`C:\w\`}, sp(`C:\w`)},
		{[]string{`c:/w/x/../y`}, sp(`c:\w\y`)},
		{[]string{`C:\`}, sp(`C:\`)},
		{[]string{`C:`}, sp(`C:\`)},
		{[]string{`C:x`}, sp(`C:\x`)},
		{[]string{`\x`}, nil},
		{[]string{`/x/y`}, nil},
		{[]string{`x`}, nil},
		{[]string{``}, nil},
		{[]string{`\\srv\share`}, sp(`\\srv\share\`)},
		{[]string{`\\srv\share\`}, sp(`\\srv\share\`)},
		{[]string{`\\srv\share\a\..\..`}, sp(`\\srv\share\`)},
		{[]string{`//srv/share/a`}, sp(`\\srv\share\a`)},
		{[]string{`\\srv`}, nil},
		{[]string{`\\srv\`}, nil},
		{[]string{`\\?\C:\x`}, sp(`\\?\C:\x`)},
		{[]string{`\\.\PIPE\a`}, sp(`\\.\PIPE\a`)},
		{[]string{`\\?\UNC\s\h\x`}, sp(`\\?\UNC\s\h\x`)},
		{[]string{`C:\w`, `deck.pptx`}, sp(`C:\w\deck.pptx`)},
		{[]string{`C:\w`, `a\..\..\..\b`}, sp(`C:\b`)},
		{[]string{`C:\w`, `\x`}, sp(`C:\x`)},
		{[]string{`C:\w`, `/x`}, sp(`C:\x`)},
		{[]string{`C:\w`, `C:x`}, sp(`C:\w\x`)},
		{[]string{`C:\w`, `c:x`}, sp(`c:\w\x`)},
		{[]string{`C:\w`, `D:x`}, sp(`D:\x`)},
		{[]string{`C:\w`, `D:\x`}, sp(`D:\x`)},
		{[]string{`C:\w`, ``}, sp(`C:\w`)},
		{[]string{`C:\w`, `.`}, sp(`C:\w`)},
		{[]string{`C:\w`, `..`}, sp(`C:\`)},
		{[]string{`C:\w`, `a/b\c.pptx`}, sp(`C:\w\a\b\c.pptx`)},
		{[]string{`\\srv\share\w`, `\x`}, sp(`\\srv\share\x`)},
		{[]string{`\\srv\share\w`, `..\..\..`}, sp(`\\srv\share\`)},
		{[]string{`\\srv\share\w`, `C:x`}, sp(`C:\x`)},
		{[]string{`\\SRV\Share`, `\\srv\share\q`}, sp(`\\srv\share\q`)},
		{[]string{`C:\w`, `\\srv\share\x`}, sp(`\\srv\share\x`)},
		{[]string{`D:\a`, `C:\w`, `C:x`}, sp(`C:\w\x`)},
		{[]string{`C:\w`, `\\?\D:\x`}, sp(`\\?\D:\x`)},
		{[]string{`C:\w\.`, `x\.\y\`}, sp(`C:\w\x\y`)},
		{[]string{`C:\w`, `decks/中文.pptx`}, sp(`C:\w\decks\中文.pptx`)},
		{[]string{`C:\w`, `...`}, sp(`C:\w\...`)},
		{[]string{`C:\w`, `..foo`}, sp(`C:\w\..foo`)},
		{[]string{`x`, `C:\w`}, sp(`C:\w`)},
		{[]string{`\x`, `C:y`}, sp(`C:\x\y`)},
	} {
		got, ok := Win32Resolve(c.args...)
		key := ""
		for i, a := range c.args {
			if i > 0 {
				key += "|"
			}
			key += a
		}
		switch {
		case c.want == nil || perDrive[key]:
			if ok {
				t.Errorf("Win32Resolve(%q) = %q, want a deferral", c.args, got)
			}
		case !ok || got != *c.want:
			t.Errorf("Win32Resolve(%q) = %q %v, want %q", c.args, got, ok, *c.want)
		}
	}
}
