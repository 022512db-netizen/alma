//go:build windows

package turns

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// TestNativeBashWindowsFixture replays what Node's shellManager did on this
// machine (electron/tools/nativeBashWindows.go.test.ts records it): the same
// spawn config, run by Go, must give Node's output, exit, timeout, cap and
// kill results, and the approval analysis must agree or go to Node.
func TestNativeBashWindowsFixture(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "native_bash_windows.json"))
	if err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(os.TempDir(), "alma-nbw")
	root := filepath.Join(base, "work")
	msys := func(p string) string { return "/" + strings.ToLower(p[:1]) + "/" + strings.ReplaceAll(p[3:], `\`, "/") }
	fillBase := strings.NewReplacer("{base}", base, "{basefwd}", filepath.ToSlash(base), "{msysbase}", msys(base)).Replace
	unfill := strings.NewReplacer(base, "{base}", filepath.ToSlash(base), "{basefwd}", msys(base), "{msysbase}").Replace

	var fx struct {
		Cfg   nodebridge.TurnNativeBash `json:"cfg"`
		Extra map[string]string         `json:"extra"`
		Fg    []struct {
			Cmd       string          `json:"cmd"`
			TimeoutMs int             `json:"timeoutMs"`
			Mark      string          `json:"mark"`
			Marker    *bool           `json:"marker"`
			Stdout    json.RawMessage `json:"stdout"`
			Stderr    json.RawMessage `json:"stderr"`
			ExitCode  int             `json:"exitCode"`
			TimedOut  bool            `json:"timedOut"`
		} `json:"fg"`
		Bg []struct {
			Cmd         string          `json:"cmd"`
			TimeoutMs   int             `json:"timeoutMs"`
			KillAfterMs int             `json:"killAfterMs"`
			Mark        string          `json:"mark"`
			Marker      *bool           `json:"marker"`
			Kill        json.RawMessage `json:"kill"`
			Stdout      json.RawMessage `json:"stdout"`
			Stderr      json.RawMessage `json:"stderr"`
			OutTrunc    bool            `json:"stdoutTruncated"`
			ErrTrunc    bool            `json:"stderrTruncated"`
			Running     bool            `json:"running"`
			ExitCode    *int            `json:"exitCode"`
			Signal      *string         `json:"signal"`
			TimedOut    bool            `json:"timedOut"`
		} `json:"bg"`
		Gate []struct {
			Cmd             string `json:"cmd"`
			Root            string `json:"root"`
			NeedsPermission *bool  `json:"needsPermission"`
		} `json:"gate"`
	}
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatal(err)
	}
	// The spawn config Node built, in this run's paths (the expected outputs
	// keep the placeholders; Go's output is unfilled before comparing).
	cfg := &fx.Cfg
	cfg.CliDir, cfg.ScratchDir = fillBase(cfg.CliDir), fillBase(cfg.ScratchDir)
	for k, v := range cfg.Env {
		cfg.Env[k] = fillBase(v)
	}
	// The CLI directory keeps Node's {pid} placeholder: only its spelling on
	// $PATH is compared.

	_ = os.RemoveAll(base)
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	_ = os.MkdirAll(cfg.ScratchDir, 0o755)
	_ = os.MkdirAll(cfg.CliDir, 0o755)

	digest := func(s string) string {
		s = unfill(s)
		u := utf16.Encode([]rune(s))
		if len(u) <= 4000 {
			b, _ := json.Marshal(s)
			return string(b)
		}
		b := make([]byte, 2*len(u))
		for i, c := range u {
			b[2*i], b[2*i+1] = byte(c), byte(c>>8)
		}
		h := sha256.Sum256(b)
		d, _ := json.Marshal(map[string]any{"len": len(u), "head": string(utf16.Decode(u[:40])), "tail": string(utf16.Decode(u[len(u)-40:])),
			"sha": hex.EncodeToString(h[:])})
		return string(d)
	}
	norm := func(r json.RawMessage) string {
		var v any
		_ = json.Unmarshal(r, &v)
		b, _ := json.Marshal(v)
		return string(b)
	}
	// The fixture is Node's output, which reads everything as UTF-8. Go reads
	// a native program's output in the system code page (Discord: WuSix), so
	// on a Chinese system (936) these come out as text, not U+FFFD.
	cpWant := map[string]string{}
	if bashCodepage() == 936 {
		cpWant = map[string]string{
			"fg stdout cmd //c \"echo 中文\"":                                           "中文\r\n",
			"fg stdout printf 'x\\xed\\xa0\\x80y\\xc0\\xafz\\xf4\\x90\\x80\\x80w\\n'": "x頎€y蜡z魫€€w\n",
			"fg stderr cmd //c set | findstr /b /i \"zed nonascii quote ci= debian\"": "FINDSTR: 无法打开 I:/\r\nFINDSTR: 无法打开 zed nonascii quote ci= debian\r\n",
			"bg stdout printf 'a\\r\\n\\xff\\xfeb\\n'; cmd //c \"echo 中文\"":           "a\r\n\uFFFD\uFFFDb\n中文\r\n",
		}
	}
	wantOf := func(kind, cmd string, r json.RawMessage) string {
		if w, ok := cpWant[kind+" "+cmd]; ok {
			b, _ := json.Marshal(w)
			return string(b)
		}
		return norm(r)
	}
	waitMarker := func(name string) bool {
		time.Sleep(5 * time.Second)
		_, err := os.Stat(filepath.Join(root, name))
		return err == nil
	}

	for _, c := range fx.Fg {
		if !bashWinCertain(cfg, root, c.Cmd) {
			t.Errorf("fg %q: Go would hand it to Node", c.Cmd)
			continue
		}
		timeout := 30 * time.Second
		if c.TimeoutMs > 0 {
			timeout = time.Duration(c.TimeoutMs) * time.Millisecond
		}
		r, err := runBashForeground(context.Background(), newBashSpawn(cfg, root, c.Cmd, fx.Extra), bashFgOpts{timeout: timeout, explicit: true, command: c.Cmd})
		if err != nil {
			t.Errorf("fg %q: %v", c.Cmd, err)
			continue
		}
		if got, want := digest(r.stdout), wantOf("fg stdout", c.Cmd, c.Stdout); got != want {
			t.Errorf("fg %q stdout\n got %s\nwant %s", c.Cmd, got, want)
		}
		if got, want := digest(r.stderr), wantOf("fg stderr", c.Cmd, c.Stderr); got != want {
			t.Errorf("fg %q stderr\n got %s\nwant %s", c.Cmd, got, want)
		}
		if r.exitCode != c.ExitCode || r.timedOut != c.TimedOut {
			t.Errorf("fg %q: exit %d timedOut %v, Node %d %v", c.Cmd, r.exitCode, r.timedOut, c.ExitCode, c.TimedOut)
		}
		if c.Mark != "" {
			if got := waitMarker(c.Mark); c.Marker == nil || got != *c.Marker {
				t.Errorf("fg %q: grandchild marker %v, Node %v", c.Cmd, got, c.Marker)
			}
		}
	}

	for _, c := range fx.Bg {
		if !bashWinCertain(cfg, root, c.Cmd) {
			t.Errorf("bg %q: Go would hand it to Node", c.Cmd)
			continue
		}
		s, err := startBashBackground(newBashSpawn(cfg, root, c.Cmd, nil), c.Cmd, "", "", nil, time.Duration(c.TimeoutMs)*time.Millisecond)
		if err != nil {
			t.Errorf("bg %q: %v", c.Cmd, err)
			continue
		}
		if c.KillAfterMs > 0 {
			time.Sleep(time.Duration(c.KillAfterMs) * time.Millisecond)
			out, err := nativeKillShell(jsjson.Obj("shell_id", s.id))
			if err != nil {
				t.Fatal(err)
			}
			o := out.(*jsjson.Object)
			k, _ := o.Get("killed")
			sig, _ := o.Get("signal")
			got, _ := json.Marshal(map[string]any{"killed": k, "signal": sig})
			if want := norm(c.Kill); string(got) != want {
				t.Errorf("bg %q kill %s, Node %s", c.Cmd, got, want)
			}
		}
		select {
		case <-s.done:
		case <-time.After(60 * time.Second):
		}
		snap := s.snapshot()
		if got, want := digest(snap.stdout), wantOf("bg stdout", c.Cmd, c.Stdout); got != want {
			t.Errorf("bg %q stdout\n got %s\nwant %s", c.Cmd, got, want)
		}
		if got, want := digest(snap.stderr), wantOf("bg stderr", c.Cmd, c.Stderr); got != want {
			t.Errorf("bg %q stderr\n got %s\nwant %s", c.Cmd, got, want)
		}
		code := func(p *int) any {
			if p == nil {
				return nil
			}
			return *p
		}
		var sig any
		if snap.signal != "" {
			sig = snap.signal
		}
		var wantSig any
		if c.Signal != nil {
			wantSig = *c.Signal
		}
		if snap.outTrunc != c.OutTrunc || snap.errTrunc != c.ErrTrunc || snap.running != c.Running || code(snap.exitCode) != code(c.ExitCode) ||
			sig != wantSig || snap.timedOut != c.TimedOut {
			t.Errorf("bg %q: trunc %v/%v running %v exit %v signal %v timedOut %v; Node %v/%v %v %v %v %v", c.Cmd, snap.outTrunc, snap.errTrunc,
				snap.running, code(snap.exitCode), sig, snap.timedOut, c.OutTrunc, c.ErrTrunc, c.Running, code(c.ExitCode), wantSig, c.TimedOut)
		}
		if c.Mark != "" {
			if got := waitMarker(c.Mark); c.Marker == nil || got != *c.Marker {
				t.Errorf("bg %q: grandchild marker %v, Node %v", c.Cmd, got, c.Marker)
			}
		}
	}

	fill := strings.NewReplacer("{ROOT}", strings.ToUpper(root), "{rootfwd}", filepath.ToSlash(root), "{msysroot}", msys(root), "{root}", root).Replace
	handed := 0
	for _, c := range fx.Gate {
		r := root
		if c.Root != "" {
			r = fill(c.Root)
		}
		cmd := fill(c.Cmd)
		if !bashWinCertain(cfg, r, cmd) {
			handed++
			continue
		}
		want := c.NeedsPermission != nil && !*c.NeedsPermission
		if got := bashSkipsGate(cmd, r, nil); got != want {
			t.Errorf("gate %q (root %q): Go skips %v, Node needsPermission %v", c.Cmd, c.Root, got, c.NeedsPermission)
		}
	}
	t.Logf("gate: %d of %d handed to Node", handed, len(fx.Gate))
}

func TestLibuvQuoteArg(t *testing.T) {
	for in, want := range map[string]string{
		``:             `""`,
		`abc`:          `abc`,
		`a b`:          `"a b"`,
		`a\b`:          `a\b`,
		`a\ b`:         `"a\ b"`,
		`a"b`:          `"a\"b"`,
		`a\"b`:         `"a\\\"b"`,
		`a b\`:         `"a b\\"`,
		`a b\\`:        `"a b\\\\"`,
		`\\srv\x y\`:   `"\\srv\x y\\"`,
		`C:\a b\c.exe`: `"C:\a b\c.exe"`,
	} {
		if got := libuvQuoteArg(in); got != want {
			t.Errorf("%q: %s, want %s", in, got, want)
		}
	}
	env := bashEnvList(map[string]string{"Path": "x", "PATH": "y", "b": "1", "A": "2", "_z": "3"})
	if got := strings.Join(env, ","); got != "A=2,b=1,PATH=y,_z=3" {
		t.Errorf("env %s", got)
	}
	if bashPathEntry(`C:\Users\a b\cli-1`) != "/c/Users/a b/cli-1" || bashPathEntry(`\\srv\x`) != "//srv/x" {
		t.Error("msys")
	}
}
