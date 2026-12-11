package herdr

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// G315: a WSL pane's command roots (commands.test.ts wslCommandRoots),
// every OS, with fake hosts and homes.
func TestG315WslRoots(t *testing.T) {
	toHost := func(posix string) string { return `\\wsl.localhost\Ubuntu` + strings.ReplaceAll(posix, "/", `\`) }
	none := func(string) string { return "" }
	type roots struct {
		home, host string
		ok         bool
	}
	check := func(cwd string, toHost, guestHome func(string) string, want roots) {
		t.Helper()
		home, host, ok := wslRoots(cwd, toHost, guestHome)
		if got := (roots{home, host, ok}); got != want {
			t.Errorf("%q: %+v, want %+v", cwd, got, want)
		}
	}
	check("/home/u/app", toHost, none, roots{`\\wsl.localhost\Ubuntu\home\u`, `\\wsl.localhost\Ubuntu\home\u\app`, true})
	check(`\\wsl$\Debian\root\x`, toHost, none, roots{`\\wsl$\Debian\root`, `\\wsl$\Debian\root\x`, true})
	check("/home/u", toHost, none, roots{`\\wsl.localhost\Ubuntu\home\u`, `\\wsl.localhost\Ubuntu\home\u`, true})
	check("/mnt/c/src", toHost, func(d string) string {
		if d == "Ubuntu" {
			return "/home/me"
		}
		return ""
	}, roots{`\\wsl.localhost\Ubuntu\home\me`, `\\wsl.localhost\Ubuntu\mnt\c\src`, true})
	check("/mnt/c/src", toHost, none, roots{})
	check("/mnt/c/src", toHost, func(string) string { return "relative" }, roots{})
	check(`C:\Users\u\app`, toHost, none, roots{})
	check("/home/u/app", none, none, roots{})
	check("", toHost, none, roots{})
	check("//srv/share", toHost, none, roots{})
	check(`//wsl.localhost/Ubuntu/home/u/app`, toHost, none, roots{`//wsl.localhost/Ubuntu\home\u`, `//wsl.localhost/Ubuntu/home/u/app`, true})
}

// wslHomeOf asks wsl.exe once per distro (a fake one here).
func TestG315WslHomeOf(t *testing.T) {
	old := wslHomeExec
	t.Cleanup(func() {
		wslHomeExec = old
		wslHomes.Lock()
		wslHomes.of = map[string]string{}
		wslHomes.Unlock()
	})
	var calls [][]string
	wslHomeExec = func(_ context.Context, args ...string) ([]byte, error) {
		calls = append(calls, args)
		switch args[1] {
		case "Ubuntu":
			return []byte(" /home/me\n"), nil
		case "Odd":
			return []byte("not a path"), nil
		}
		return nil, errors.New("no such distro")
	}
	for range 2 {
		if h := wslHomeOf("Ubuntu"); h != "/home/me" {
			t.Fatalf("Ubuntu: %q", h)
		}
		if h := wslHomeOf("Odd"); h != "" {
			t.Fatalf("Odd: %q", h)
		}
		if h := wslHomeOf("Gone"); h != "" {
			t.Fatalf("Gone: %q", h)
		}
	}
	if len(calls) != 3 || !reflect.DeepEqual(calls[0], []string{"-d", "Ubuntu", "-e", "sh", "-c", `printf %s "$HOME"`}) {
		t.Fatalf("calls %q", calls)
	}
}
