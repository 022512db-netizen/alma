package parser

import "strings"

// A backslash in a Windows path is a separator, not an escape: CommonMark
// reads C:\Users\me\.config as C:\Users\me.config, the backslash before a
// punctuation mark taken for an escape, so a path shown in a chat lost a
// character and copied broken (yetone/alma-releases#959: a Skill load's
// "read it as" path). One that is in a path keeps its backslash: in the
// run of text with no space or quote before it there is a drive (C:\), a
// share (\\host), or a relative start (.\ ..\ ~\ %NAME%\).

// pathRunStop ends the run of text a path is read in, looking back.
func pathRunStop(c byte) bool {
	switch c {
	case ' ', '\t', '\n', '\r', '"', '\'', '(', '<', '[', '`', '|', '>':
		return true
	}
	return false
}

func isASCIIAlnum(c byte) bool { return isASCIILetter(c) || c >= '0' && c <= '9' }

// pathRunStart is where the run of text that the byte at i ends starts.
func pathRunStart(s string, i int) int {
	for i > 0 && !pathRunStop(s[i-1]) {
		i--
	}
	return i
}

// inWindowsPath reports whether the backslash at bs separates the parts
// of a Windows path.
func inWindowsPath(s string, bs int) bool {
	seg := s[pathRunStart(s, bs) : bs+1] // the backslash at bs included
	for p := 0; p+2 < len(seg); p++ {
		// A drive, C:\, not after a letter or digit (not inside a word).
		if isASCIILetter(seg[p]) && seg[p+1] == ':' && seg[p+2] == '\\' && (p == 0 || !isASCIIAlnum(seg[p-1])) {
			return true
		}
	}
	switch {
	case len(seg) > 2 && seg[0] == '\\' && seg[1] == '\\', // a share
		strings.HasPrefix(seg, `.\`), strings.HasPrefix(seg, `..\`), strings.HasPrefix(seg, `~\`):
		return true
	case seg[0] == '%':
		j := strings.IndexByte(seg[1:], '%')
		return j > 0 && seg[j+2] == '\\'
	}
	return false
}

// uncStart reports whether the backslash at bs opens a share, \\host.
func uncStart(s string, bs int) bool {
	return pathRunStart(s, bs) == bs && bs+2 < len(s) && s[bs+1] == '\\' && isASCIIAlnum(s[bs+2])
}
