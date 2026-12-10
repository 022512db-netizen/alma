package sysclip

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestToolFor(t *testing.T) {
	none := func(string) string { return "" }
	wl := func(k string) string {
		if k == "WAYLAND_DISPLAY" {
			return "wayland-0"
		}
		return ""
	}
	for _, c := range []struct {
		goos   string
		getenv func(string) string
		read   string
		write  string
	}{
		{"darwin", wl, "pbpaste", "pbcopy"},
		{"linux", wl, "wl-paste --no-newline --type text", "wl-copy --type text/plain;charset=utf-8"},
		{"linux", none, "xclip -selection clipboard -o", "xclip -selection clipboard -i"},
		{"freebsd", none, "xclip -selection clipboard -o", "xclip -selection clipboard -i"},
	} {
		tl := ToolFor(c.goos, c.getenv)
		if strings.Join(tl.Read, " ") != c.read || strings.Join(tl.Write, " ") != c.write {
			t.Fatalf("%s: %+v", c.goos, tl)
		}
	}
	w := ToolFor("windows", none)
	if w.Read[0] != "powershell.exe" || !strings.Contains(w.Read[4], "Get-Clipboard -Raw") || !strings.Contains(w.Write[4], "Set-Clipboard") {
		t.Fatalf("%+v", w)
	}
}

func TestToolEnv(t *testing.T) {
	for _, c := range []struct {
		env  []string
		adds bool
	}{
		{[]string{"HOME=/h"}, true},
		{[]string{"LANG=en_US.UTF-8"}, false},
		{[]string{"LANG=zh_CN.utf8"}, false},
		{[]string{"LC_CTYPE=C", "LANG=en_US.UTF-8"}, true},
		{[]string{"LC_ALL=", "LC_CTYPE=UTF-8"}, false},
		{[]string{"LC_ALL=C"}, true},
	} {
		out := ToolEnv(c.env)
		added := len(out) == len(c.env)+1 && out[len(out)-1] == "LC_ALL=en_US.UTF-8"
		if added != c.adds || len(out) < len(c.env) {
			t.Fatalf("%v: %v", c.env, out)
		}
	}
}

func TestClipboardReadWrite(t *testing.T) {
	var calls []string
	var inputs []*string
	var envs [][]string
	fail := false
	c := &Clipboard{
		GOOS:    "darwin",
		Getenv:  func(string) string { return "" },
		Environ: func() []string { return []string{"HOME=/h"} },
		Run: func(ctx context.Context, argv, env []string, input *string) (string, error) {
			if _, ok := ctx.Deadline(); !ok {
				t.Error("no timeout")
			}
			calls = append(calls, strings.Join(argv, " "))
			inputs = append(inputs, input)
			envs = append(envs, env)
			if fail {
				return "", errors.New("pbpaste exited with 1")
			}
			return "你好", nil
		},
	}
	if text, ok := c.Read(context.Background()); !ok || text != "你好" {
		t.Fatal(text, ok)
	}
	if err := c.Write(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	if strings.Join(calls, "|") != "pbpaste|pbcopy" || inputs[0] != nil || inputs[1] == nil || *inputs[1] != "hi" {
		t.Fatal(calls, inputs)
	}
	if strings.Join(envs[0], " ") != "HOME=/h LC_ALL=en_US.UTF-8" {
		t.Fatal(envs[0])
	}
	fail = true
	if text, ok := c.Read(context.Background()); ok || text != "" {
		t.Fatal(text, ok)
	}
	if err := c.Write(context.Background(), "x"); err == nil {
		t.Fatal("no error")
	}
}
