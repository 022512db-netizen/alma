//go:build linux && (amd64 || arm64)

package linux

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

const testLoginArg = "--mygo-opened-at-login"

func TestParseExec(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  []string
	}{
		{`"/home/u/Applications/alma-0.4.493-linux-x86_64.AppImage" --mygo-opened-at-login`,
			[]string{"/home/u/Applications/alma-0.4.493-linux-x86_64.AppImage", "--mygo-opened-at-login"}},
		{`alma --flag`, []string{"alma", "--flag"}},
		{`  /usr/bin/alma   %u  `, []string{"/usr/bin/alma", "%u"}},
		{`"/a b/c" "x y"`, []string{"/a b/c", "x y"}},
		{`"/a\\"q\\$\\\\b%%c"`, []string{`/a"q$\b%c`}}, // as execArg writes it
		{`"/a\sb"`, []string{"/a b"}},
		{`"/unterminated`, nil},
		{``, nil},
	} {
		got := parseExec(unescapeEntryString(tc.value))
		if !slices.Equal(got, tc.want) {
			t.Errorf("parseExec(%q) = %q, want %q", tc.value, got, tc.want)
		}
	}
}

// TestExecRoundTrip checks that what SetOpenAtLogin writes parses back to
// the same program.
func TestExecRoundTrip(t *testing.T) {
	for _, p := range []string{"/home/u/Apps/alma.AppImage", `/we ird/"q"/$x/\b/%u/` + "`c`"} {
		got := parseExec(unescapeEntryString(execArg(p) + " " + testLoginArg))
		if want := []string{p, testLoginArg}; !slices.Equal(got, want) {
			t.Errorf("round trip of %q = %q, want %q", p, got, want)
		}
	}
}

func writeExe(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// loginEnv points the autostart directory into a temporary home and makes
// the running executable an AppImage there. It returns the directory.
func loginEnv(t *testing.T, appImage string) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	exe := filepath.Join(dir, appImage)
	writeExe(t, exe)
	t.Setenv("APPIMAGE", exe)
	return dir
}

func readEntry(t *testing.T, id string) string {
	t.Helper()
	data, err := os.ReadFile(autostartEntry(id))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestOpenAtLoginFollowsTheProgram(t *testing.T) {
	dir := loginEnv(t, "app-1.0.0.AppImage")
	a := appController{}
	const id, name = "com.example.app", "App"
	if a.OpenAtLogin(id, name, testLoginArg) {
		t.Fatal("OpenAtLogin with no entry = true")
	}
	if err := a.SetOpenAtLogin(true, id, name, testLoginArg); err != nil {
		t.Fatal(err)
	}
	if !a.OpenAtLogin(id, name, testLoginArg) {
		t.Fatal("OpenAtLogin after SetOpenAtLogin(true) = false")
	}
	// The update removes the build the entry names.
	if err := os.Remove(filepath.Join(dir, "app-1.0.0.AppImage")); err != nil {
		t.Fatal(err)
	}
	if a.OpenAtLogin(id, name, testLoginArg) {
		t.Fatal("OpenAtLogin with the program gone = true")
	}
	// Not executable is as good as gone.
	writeExe(t, filepath.Join(dir, "app-1.0.0.AppImage"))
	if err := os.Chmod(filepath.Join(dir, "app-1.0.0.AppImage"), 0o644); err != nil {
		t.Fatal(err)
	}
	if a.OpenAtLogin(id, name, testLoginArg) {
		t.Fatal("OpenAtLogin with the program not executable = true")
	}
}

func TestOpenAtLoginLooksUpBareNames(t *testing.T) {
	dir := loginEnv(t, "app.AppImage")
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	writeExe(t, filepath.Join(bin, "app-launch"))
	t.Setenv("PATH", bin)
	const id = "com.example.app"
	path := autostartEntry(id)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	a := appController{}
	for exec, want := range map[string]bool{"app-launch " + testLoginArg: true, "missing-launch " + testLoginArg: false} {
		if err := os.WriteFile(path, []byte("[Desktop Entry]\nType=Application\nExec="+exec+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := a.OpenAtLogin(id, "App", testLoginArg); got != want {
			t.Errorf("OpenAtLogin with Exec=%s = %v, want %v", exec, got, want)
		}
	}
}

func TestOpenAtLoginDisabled(t *testing.T) {
	loginEnv(t, "app.AppImage")
	a := appController{}
	const id = "com.example.app"
	if err := a.SetOpenAtLogin(true, id, "App", testLoginArg); err != nil {
		t.Fatal(err)
	}
	path := autostartEntry(id)
	for _, extra := range []string{"Hidden=true\n", "X-GNOME-Autostart-enabled=false\n"} {
		data := readEntry(t, id)
		if err := os.WriteFile(path, []byte(data+extra), 0o644); err != nil {
			t.Fatal(err)
		}
		if a.OpenAtLogin(id, "App", testLoginArg) {
			t.Errorf("OpenAtLogin with %q = true", extra)
		}
		if err := a.SetOpenAtLogin(true, id, "App", testLoginArg); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRefreshOpenAtLoginRepointsAStaleEntry(t *testing.T) {
	dir := loginEnv(t, "app-1.0.0.AppImage")
	a := appController{}
	const id, name = "com.example.app", "App"
	if err := a.SetOpenAtLogin(true, id, name, testLoginArg); err != nil {
		t.Fatal(err)
	}
	// Update to 1.0.1: the old build goes, the new one runs.
	if err := os.Remove(filepath.Join(dir, "app-1.0.0.AppImage")); err != nil {
		t.Fatal(err)
	}
	next := filepath.Join(dir, "app-1.0.1.AppImage")
	writeExe(t, next)
	t.Setenv("APPIMAGE", next)

	if err := a.RefreshOpenAtLogin(id, name, testLoginArg); err != nil {
		t.Fatal(err)
	}
	want := "[Desktop Entry]\nType=Application\nName=App\nExec=" + execArg(next) + " " + testLoginArg +
		"\nTerminal=false\nX-GNOME-Autostart-enabled=true\n"
	if got := readEntry(t, id); got != want {
		t.Fatalf("entry after refresh =\n%s\nwant\n%s", got, want)
	}
	if !a.OpenAtLogin(id, name, testLoginArg) {
		t.Fatal("OpenAtLogin after refresh = false")
	}
}

func TestRefreshOpenAtLoginLeavesOtherEntriesAlone(t *testing.T) {
	dir := loginEnv(t, "app-1.0.1.AppImage")
	const id, name = "com.example.app", "App"
	other := filepath.Join(dir, "other-copy")
	writeExe(t, other)
	gone := filepath.Join(dir, "app-1.0.0.AppImage")
	a := appController{}
	for _, entry := range []string{
		// The program exists: another copy of the app, or a wrapper.
		"[Desktop Entry]\nType=Application\nName=App\nExec=" + execArg(other) + " " + testLoginArg + "\nX-GNOME-Autostart-enabled=true\n",
		// Turned off.
		"[Desktop Entry]\nType=Application\nName=App\nExec=" + execArg(gone) + " " + testLoginArg + "\nX-GNOME-Autostart-enabled=false\n",
		"[Desktop Entry]\nType=Application\nName=App\nExec=" + execArg(gone) + " " + testLoginArg + "\nHidden=true\n",
		// Edited to run something else.
		"[Desktop Entry]\nType=Application\nName=App\nExec=" + execArg(gone) + " --minimized " + testLoginArg + "\n",
		"[Desktop Entry]\nType=Application\nName=App\nExec=" + execArg(gone) + "\n",
		"[Desktop Entry]\nType=Application\nName=App\n",
	} {
		path := autostartEntry(id)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(entry), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := a.RefreshOpenAtLogin(id, name, testLoginArg); err != nil {
			t.Fatal(err)
		}
		if got := readEntry(t, id); got != entry {
			t.Errorf("refresh rewrote\n%s\nas\n%s", entry, got)
		}
	}
	// No entry: nothing is created.
	if err := os.Remove(autostartEntry(id)); err != nil {
		t.Fatal(err)
	}
	if err := a.RefreshOpenAtLogin(id, name, testLoginArg); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(autostartEntry(id)); !os.IsNotExist(err) {
		t.Fatalf("refresh with no entry: stat = %v, want not exist", err)
	}
}

// TestLauncherFor: on NixOS the binary is /nix/store/<hash>-alma/bin/alma
// (or a wrapper's .alma-wrapped beside it), and a desktop entry naming it
// keeps starting that build after an upgrade; the profile's command on PATH
// follows the upgrade (Discord: lantian_x).
func TestLauncherFor(t *testing.T) {
	const store = "/nix/store/abc-alma-0.4.1/bin"
	links := map[string]string{
		"/run/current-system/sw/bin/alma": store + "/alma",
		"/usr/bin/plain":                  "/usr/bin/plain",
	}
	look := func(n string) (string, error) {
		for p := range links {
			if filepath.Base(p) == n {
				return p, nil
			}
		}
		return "", os.ErrNotExist
	}
	resolve := func(p string) (string, error) {
		if r, ok := links[p]; ok {
			return r, nil
		}
		return "", os.ErrNotExist
	}
	for _, c := range []struct {
		exe   string
		names []string
		want  string
	}{
		{store + "/alma", []string{"alma", "alma"}, "/run/current-system/sw/bin/alma"},
		// wrapProgram: argv[0] is alma, the binary .alma-wrapped beside it.
		{store + "/.alma-wrapped", []string{"alma", ".alma-wrapped"}, "/run/current-system/sw/bin/alma"},
		// A command of that name that leads elsewhere is another program.
		{"/opt/other/alma", []string{"alma", "alma"}, "/opt/other/alma"},
		// Not a link: the binary is named as it is.
		{"/usr/bin/plain", []string{"plain", "plain"}, "/usr/bin/plain"},
		{"/home/u/alma", []string{"nothere"}, "/home/u/alma"},
	} {
		if got := launcherFor(c.exe, c.names, look, resolve); got != c.want {
			t.Errorf("launcherFor(%q, %v) = %q, want %q", c.exe, c.names, got, c.want)
		}
	}
}
