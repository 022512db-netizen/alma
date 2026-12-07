//go:build linux && (amd64 || arm64)

package linux

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Starting at login follows the XDG autostart specification: a desktop
// entry in $XDG_CONFIG_HOME/autostart.
//
// The entry names the executable that wrote it, which for an AppImage is
// the version's own file ($APPIMAGE). An update that replaces that file
// leaves the entry pointing at nothing, and the desktop (gnome-session,
// systemd-xdg-autostart-generator) skips it. So OpenAtLogin reports false
// for an entry whose program is gone, and RefreshOpenAtLogin, which Run
// calls on every launch, points such an entry at the running build.

func autostartEntry(id string) string {
	return filepath.Join(xdgDir("XDG_CONFIG_HOME", ".config"), "autostart", desktopName(id)+".desktop")
}

func (a appController) SetOpenAtLogin(open bool, id, name, arg string) error {
	path := autostartEntry(id)
	if !open {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	return writeAutostartEntry(path, name, arg)
}

// writeAutostartEntry writes the entry that starts the running executable
// with arg.
func writeAutostartEntry(path, name, arg string) error {
	exe, err := launcher()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	entry := "[Desktop Entry]\nType=Application\nName=" + entryString(name) + "\nExec=" + execArg(exe) + " " + arg +
		"\nTerminal=false\nX-GNOME-Autostart-enabled=true\n"
	return writeFileAtomic(path, []byte(entry))
}

func (a appController) OpenAtLogin(id, name, arg string) bool {
	data, err := os.ReadFile(autostartEntry(id))
	if err != nil {
		return false
	}
	return parseAutostart(string(data)).starts()
}

// RefreshOpenAtLogin points the autostart entry at the running executable
// when the program it names no longer exists, as after an update replaced
// a versioned AppImage. An entry the user turned off, one whose program
// still exists (another copy of the app, a wrapper) and one edited to run
// anything but a program with arg are left alone.
func (a appController) RefreshOpenAtLogin(id, name, arg string) error {
	return refreshAutostart(autostartEntry(id), name, arg)
}

func refreshAutostart(path, name, arg string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	e := parseAutostart(string(data))
	if !e.enabled || len(e.exec) != 2 || e.exec[1] != arg {
		return nil
	}
	if programExists(e.exec[0]) {
		// An entry made before launcher named the store path itself: it
		// moves to the profile's command once there is one.
		if !inNixStore(e.exec[0]) {
			return nil
		}
		if l, err := launcher(); err != nil || inNixStore(l) {
			return err
		}
	}
	return writeAutostartEntry(path, name, arg)
}

// autostartInfo is what a desktop entry says about starting at login.
type autostartInfo struct {
	enabled bool
	exec    []string // the Exec command line, unquoted; nil when missing or malformed
}

// starts reports whether the desktop will start the entry: it is enabled
// and its program exists.
func (e autostartInfo) starts() bool {
	return e.enabled && len(e.exec) > 0 && programExists(e.exec[0])
}

// parseAutostart reads the [Desktop Entry] group of an autostart entry.
func parseAutostart(data string) autostartInfo {
	info := autostartInfo{enabled: true}
	group := ""
	for _, line := range strings.Split(data, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}
		if line[0] == '[' {
			group = line
			continue
		}
		if group != "[Desktop Entry]" {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		switch key {
		case "Hidden":
			if value == "true" {
				info.enabled = false // turned off in the desktop's settings
			}
		case "X-GNOME-Autostart-enabled":
			if value == "false" {
				info.enabled = false
			}
		case "Exec":
			info.exec = parseExec(unescapeEntryString(value))
		}
	}
	return info
}

// unescapeEntryString undoes the escapes of a desktop entry string value.
func unescapeEntryString(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 == len(s) {
			b.WriteByte(s[i])
			continue
		}
		i++
		switch s[i] {
		case 's':
			b.WriteByte(' ')
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case 'r':
			b.WriteByte('\r')
		case '\\':
			b.WriteByte('\\')
		default:
			b.WriteByte('\\')
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// parseExec splits an Exec value, already unescaped as a string, into its
// arguments: double quotes group, and inside them a backslash escapes ",
// `, $ and \. "%%" is a literal "%"; field codes are kept as written. It
// returns nil for an unterminated quote.
func parseExec(s string) []string {
	var (
		args    []string
		cur     strings.Builder
		inArg   bool
		inQuote bool
	)
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case inQuote && c == '"':
			inQuote = false
		case inQuote && c == '\\' && i+1 < len(s) && strings.IndexByte("\"`$\\", s[i+1]) >= 0:
			i++
			cur.WriteByte(s[i])
		case !inQuote && (c == ' ' || c == '\t'):
			if inArg {
				args = append(args, cur.String())
				cur.Reset()
				inArg = false
			}
		case !inQuote && c == '"':
			inQuote, inArg = true, true
		case c == '%' && i+1 < len(s) && s[i+1] == '%':
			i++
			cur.WriteByte('%')
			inArg = true
		default:
			cur.WriteByte(c)
			inArg = true
		}
	}
	if inQuote {
		return nil
	}
	if inArg {
		args = append(args, cur.String())
	}
	return args
}

// programExists reports whether the desktop can run program: an
// executable file at its path, or, for a bare name, on $PATH.
func inNixStore(program string) bool { return strings.HasPrefix(program, "/nix/store/") }

func programExists(program string) bool {
	if program == "" {
		return false
	}
	_, err := exec.LookPath(program)
	return err == nil
}

// OpenedAtLogin reports false: the autostart entry passes the login
// argument instead.
func (a appController) OpenedAtLogin() bool { return false }
