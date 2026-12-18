package sidecar

import (
	"io"
	"os"
	"os/exec"
	"strings"
)

// A server that dies before it answers used to leave only its exit status
// on the didn't-start page ("alma-server exited during startup: exit
// status 1"); the reason was in native.log, which the person looking at the
// page had to find and send (Discord: Sloan). The server writes to the log
// file it inherits (app Fa6LogOutput), so what it wrote from its spawn on
// is read back from there, and the page shows its last lines.

const (
	fa6TailKeep  = 16 << 10 // bytes read back at most
	fa6TailLines = 6        // lines shown
	fa6TailWidth = 240      // runes a line is cut to
)

// fa6OutputFile is the regular file cmd's output goes to and its size now,
// or "" when it goes to a console, a pipe or nowhere.
func fa6OutputFile(cmd *exec.Cmd) (string, int64) {
	f, ok := cmd.Stderr.(*os.File)
	if !ok || f == nil || strings.HasPrefix(f.Name(), "/dev/") {
		return "", 0
	}
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return "", 0
	}
	return f.Name(), st.Size()
}

// fa6OutputSince is the last lines written to path from offset from on.
func fa6OutputSince(path string, from int64) string {
	if path == "" {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() <= from {
		return ""
	}
	if st.Size()-from > fa6TailKeep {
		from = st.Size() - fa6TailKeep
	}
	b, err := io.ReadAll(io.NewSectionReader(f, from, st.Size()-from))
	if err != nil {
		return ""
	}
	return fa6LastLines(string(b))
}

// fa6LastLines is s's last non-empty lines, each cut to fa6TailWidth.
func fa6LastLines(s string) string {
	s = strings.ToValidUTF8(s, "")
	var out []string
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	for i := len(lines) - 1; i >= 0 && len(out) < fa6TailLines; i-- {
		l := strings.TrimSpace(lines[i])
		if l == "" {
			continue
		}
		if r := []rune(l); len(r) > fa6TailWidth {
			l = string(r[:fa6TailWidth]) + "…"
		}
		out = append(out, l)
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return strings.Join(out, "\n")
}
