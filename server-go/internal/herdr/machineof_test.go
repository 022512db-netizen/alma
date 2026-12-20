package herdr

import "testing"

// TestMachineOfIsMachineRe: MachineOf answers as machineRe does.
func TestMachineOfIsMachineRe(t *testing.T) {
	cases := []string{"", "/", "a/", "/a", "a/b", "a/b/c", "mac-1/term:3", "a\n/b", "a/b\nc", "a/\n", "a//", "é/ß", "a/\xff", "\xff/a", "term-1", "a/b\r"}
	for _, c := range cases {
		want := ""
		if m := machineRe.FindStringSubmatch(c); m != nil {
			want = m[1]
		}
		if got := MachineOf(c); got != want {
			t.Errorf("%q: %q, want %q", c, got, want)
		}
	}
}

// TestAgentWordsAreTheirRegexps: trimScriptExt and firstAppWord answer as
// scriptExt and appWord do.
func TestAgentWordsAreTheirRegexps(t *testing.T) {
	cases := []string{"", ".", "a.js", "a.JS", "a.Js", "a.mjs", "a.cjs", "a.exe", "a.EXE", "claude.exe", "a.js.js", "a.jsx", "a.ts", "js", ".js", "a.jſ", "a.eKe", "codex", "node.exe.bak", "x/y.mjs", "a.js\n", "a\n.js", "-", "a-b", "a_b c", " a", "claude code", "aé.cjs"}
	for _, c := range cases {
		if got, want := trimScriptExt(c), scriptExt.ReplaceAllString(c, ""); got != want {
			t.Errorf("trimScriptExt(%q) = %q, want %q", c, got, want)
		}
		if got, want := firstAppWord(c), appWord.Split(c, 2)[0]; got != want {
			t.Errorf("firstAppWord(%q) = %q, want %q", c, got, want)
		}
	}
}
