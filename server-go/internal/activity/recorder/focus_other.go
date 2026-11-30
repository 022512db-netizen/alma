//go:build !windows

package recorder

// frontmostAppNative reads nothing here: the probe is PowerShell's (a
// server answering for Windows elsewhere, tests) or xdotool's.
func frontmostAppNative() (string, bool, error) { return "", false, nil }
