package winshell

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeEnv is a Node child's process.env; fakeFS the files that exist.
func fakeEnv(m map[string]string) Env { return func(k string) string { return m[k] } }

func fakeFS(paths ...string) Exists {
	set := map[string]bool{}
	for _, p := range paths {
		set[p] = true
	}
	return func(p string) bool { return set[p] }
}

func TestG292Resolve(t *testing.T) {
	sep := string(os.PathListSeparator)
	gitDir := filepath.Join("D:", "tools", "Git")
	onPath := filepath.Join(gitDir, "cmd")
	bash := filepath.Join(gitDir, "bin", "bash.exe")
	pf := filepath.Join("E:", "Apps")
	pfBash := filepath.Join(pf, "Git", "bin", "bash.exe")
	pwshDir := filepath.Join("F:", "pwsh")
	pwsh := filepath.Join(pwshDir, "pwsh.exe")
	pf7 := filepath.Join(pf, "PowerShell", "7", "pwsh.exe")
	store := filepath.Join("G:", "Local", "Microsoft", "WindowsApps", "pwsh.exe")
	env := map[string]string{"PATH": sep + onPath + sep + sep + pwshDir, "ProgramFiles": pf, "LOCALAPPDATA": filepath.Join("G:", "Local")}

	cases := []struct {
		name  string
		pref  string
		env   map[string]string
		files []string
		want  Info
	}{
		{"git.cmd on PATH", "auto", env, []string{filepath.Join(onPath, "git.cmd"), bash, pwsh},
			Info{Path: bash, Args: []string{"-l", "-c"}, Type: "bash"}},
		{"git without bash falls to ProgramFiles", "gitbash", env, []string{filepath.Join(onPath, "git.exe"), pfBash},
			Info{Path: pfBash, Args: []string{"-l", "-c"}, Type: "bash"}},
		{"powershell preferred", "powershell", env, []string{filepath.Join(onPath, "git.exe"), bash, pwsh},
			Info{Path: pwsh, Args: []string{"-Command"}, Type: "powershell"}},
		{"no git: pwsh 7 install", "auto", map[string]string{"ProgramFiles": pf}, []string{pf7},
			Info{Path: pf7, Args: []string{"-Command"}, Type: "powershell"}},
		{"no git: Store pwsh", "auto", env, []string{store},
			Info{Path: store, Args: []string{"-Command"}, Type: "powershell"}},
		{"nothing: Windows PowerShell", "gitbash", map[string]string{}, nil,
			Info{Path: "powershell.exe", Args: []string{"-Command"}, Type: "powershell"}},
		{"default ProgramFiles", "auto", map[string]string{}, []string{filepath.Join(`C:\Program Files`, "Git", "bin", "bash.exe")},
			Info{Path: filepath.Join(`C:\Program Files`, "Git", "bin", "bash.exe"), Args: []string{"-l", "-c"}, Type: "bash"}},
	}
	for _, c := range cases {
		got := Resolve(c.pref, fakeEnv(c.env), fakeFS(c.files...))
		if got.Path != c.want.Path || got.Type != c.want.Type || strings.Join(got.Args, " ") != strings.Join(c.want.Args, " ") {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestG292PrefAndPwsh(t *testing.T) {
	for v, want := range map[any]string{"powershell": "powershell", "gitbash": "gitbash", "auto": "auto", "PowerShell": "auto", nil: "auto", 1.0: "auto"} {
		if got := Pref(v); got != want {
			t.Errorf("Pref(%v) = %q, want %q", v, got, want)
		}
	}
	if !IsPwsh(filepath.Join("x", "PWSH.EXE")) || IsPwsh("powershell.exe") || IsPwsh(filepath.Join("x", "bash.exe")) {
		t.Error("IsPwsh")
	}
}
