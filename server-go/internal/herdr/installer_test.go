package herdr

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// Ported from electron/herdr/installer.test.ts.

// The log keeps whole lines without colours, the last ones only.
func TestLogTail(t *testing.T) {
	l := NewLogTail(3)
	l.Write("out", "\x1b[1mone\x1b[0m\ntw")
	l.Write("out", "o\nthree\r\nfour\npart")
	if got := l.Text(); got != "two\nthree\nfour\npart" {
		t.Errorf("text = %q", got)
	}
	l = NewLogTail(0)
	l.Write("out", "a\nb-")
	l.Write("err", "e1\ne-")
	if got := l.Text(); got != "a\ne1\nb-\ne-" {
		t.Errorf("two streams = %q", got)
	}
}

func TestLastMeaningfulLine(t *testing.T) {
	for in, want := range map[string]string{
		"$ curl x | sh\nDownloading…\nhc: download failed: https://x\n": "hc: download failed: https://x",
		"Setting up…\nall done":         "all done",
		"":                              "",
		"boom: Error here\n----\n=====": "boom: Error here",
	} {
		if got := LastMeaningfulLine(in); got != want {
			t.Errorf("LastMeaningfulLine(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestClassifyFailure(t *testing.T) {
	for in, want := range map[string]string{
		"curl: (6) Could not resolve host: releases.herdr.dev":       "network",
		"cannot reach claude.ai: ECONNRESET":                         "network",
		"see https://www.anthropic.com/supported-countries":          "region",
		"hc: the download is damaged (checksum mismatch); try again": "checksum",
		"cp: write error: No space left on device":                   "disk",
		"mkdir: /Users/u/.local/bin: Permission denied":              "permission",
		"hc: no build for riscv64":                                   "unsupported",
		"hc: needs tar":                                              "needs",
		"something odd":                                              "failed",
	} {
		if got := ClassifyFailure(in); got != want {
			t.Errorf("ClassifyFailure(%q) = %q, want %q", in, got, want)
		}
	}
}

// The largest file written since the run began.
func TestLargestNewFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "tmp.abc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tmp.abc", "hc.tar.gz"), make([]byte, 1234), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "small"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := LargestNewFile(dir, time.Now().Add(-time.Second), 3); got != 1234 {
		t.Errorf("largest = %d", got)
	}
	if got := LargestNewFile(filepath.Join(dir, "nope"), time.Time{}, 3); got != 0 {
		t.Errorf("missing dir = %d", got)
	}
	// Too deep, or older than the run (both its mtime and ctime).
	if got := LargestNewFile(dir, time.Now().Add(-time.Second), 0); got != 1 {
		t.Errorf("depth 0 = %d", got)
	}
	if got := LargestNewFile(dir, time.Now().Add(time.Hour), 3); got != 0 {
		t.Errorf("future = %d", got)
	}
}

type installServer struct {
	mu      sync.Mutex
	scripts map[string]string
	srv     *httptest.Server
}

func newInstallServer(t *testing.T) *installServer {
	s := &installServer{scripts: map[string]string{
		// Downloads into the temp folder as the real ones do (mktemp honours TMPDIR).
		"/ok.sh":   "set -eu\nt=$(mktemp -d)\nhead -c 4000 /dev/zero > \"$t/hc.tar.gz\"\necho \"hc 1.0 installed.\"\n",
		"/fail.sh": "echo \"Downloading…\"\necho \"hc: download failed: https://releases.herdr.dev/x\" >&2\nexit 1\n",
		"/ask.sh":  "if [ -t 0 ]; then read -r a; fi\nif ( : </dev/tty ) 2>/dev/null; then echo \"has a terminal\" >&2; exit 3; fi\necho asked-nothing\n",
		"/page":    "<!doctype html><html>captive portal</html>",
		"/slow.sh": "sleep 30\n",
		"/env.sh":  "echo \"term=$TERM non=$NONINTERACTIVE prog=${TERM_PROGRAM:-none}\"\ncase \"$TMPDIR\" in */alma-install-*/tmp) echo tmp-ok;; esac\n",
	}}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		body, ok := s.scripts[r.URL.Path]
		s.mu.Unlock()
		if !ok {
			w.WriteHeader(404)
			return
		}
		w.Write([]byte(body))
	}))
	t.Cleanup(s.srv.Close)
	return s
}

// installEnv: this process's environment without proxies, in a sandbox HOME.
func installEnv(t *testing.T) []string {
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		switch k {
		case "http_proxy", "https_proxy", "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "all_proxy", "HOME":
			continue
		}
		env = append(env, kv)
	}
	return append(env, "HOME="+t.TempDir(), "TERM_PROGRAM=Apple_Terminal")
}

func installErr(t *testing.T, err error) *InstallError {
	t.Helper()
	var ie *InstallError
	if !errors.As(err, &ie) {
		t.Fatalf("err = %v, want an InstallError", err)
	}
	return ie
}

func TestRunInstaller(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX scripts")
	}
	s := newInstallServer(t)
	ctx := context.Background()
	spec := func(name string) InstallerSpec {
		return InstallerSpec{Name: "Test", Script: s.srv.URL + name, Shell: "sh", Env: installEnv(t), Dir: t.TempDir()}
	}

	t.Run("runs it with no terminal and reports the download against its size", func(t *testing.T) {
		var seen []InstallerProgress
		sp := spec("/ok.sh")
		sp.Size = func(context.Context) (int64, bool) { return 4000, true }
		out, err := RunInstaller(ctx, sp, func(p InstallerProgress) { seen = append(seen, p) })
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, "hc 1.0 installed.") {
			t.Errorf("log = %q", out)
		}
		if !reflect.DeepEqual(seen[0], InstallerProgress{Step: "download"}) {
			t.Errorf("first = %+v", seen[0])
		}
		last := seen[len(seen)-1]
		if last.Step != "install" || last.Progress == nil || *last.Progress != 1 {
			t.Errorf("last = %+v", last)
		}
	})

	t.Run("never waits for an answer", func(t *testing.T) {
		out, err := RunInstaller(ctx, spec("/ask.sh"), func(InstallerProgress) {})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, "asked-nothing") {
			t.Errorf("log = %q", out)
		}
	})

	t.Run("runs with nothing to answer and its own temp folder", func(t *testing.T) {
		out, err := RunInstaller(ctx, spec("/env.sh"), func(InstallerProgress) {})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, "term=dumb non=1 prog=none") || !strings.Contains(out, "tmp-ok") {
			t.Errorf("log = %q", out)
		}
	})

	t.Run("fails with the script's own words, a code and the whole output", func(t *testing.T) {
		_, err := RunInstaller(ctx, spec("/fail.sh"), func(InstallerProgress) {})
		ie := installErr(t, err)
		if ie.Message != "download failed: https://releases.herdr.dev/x" || ie.Code != "network" || !strings.Contains(ie.Log, "Downloading…") {
			t.Errorf("err = %+v", ie)
		}
	})

	t.Run("says so when the installer can't be fetched or a web page comes back", func(t *testing.T) {
		_, err := RunInstaller(ctx, spec("/missing.sh"), func(InstallerProgress) {})
		ie := installErr(t, err)
		if ie.Code != "network" || !strings.Contains(ie.Message, "HTTP 404") {
			t.Errorf("missing = %+v", ie)
		}
		_, err = RunInstaller(ctx, spec("/page"), func(InstallerProgress) {})
		ie = installErr(t, err)
		if ie.Code != "network" || !strings.Contains(ie.Message, "web page") {
			t.Errorf("page = %+v", ie)
		}
	})

	t.Run("stops one that runs too long", func(t *testing.T) {
		sp := spec("/slow.sh")
		sp.Timeout = 300 * time.Millisecond
		start := time.Now()
		_, err := RunInstaller(ctx, sp, func(InstallerProgress) {})
		if ie := installErr(t, err); ie.Code != "timeout" {
			t.Errorf("err = %+v", ie)
		}
		if d := time.Since(start); d > 10*time.Second {
			t.Errorf("took %v", d)
		}
	})
}

// TestInstallerMirrorsNode: the parts of installer.ts this port follows.
func TestInstallerMirrorsNode(t *testing.T) {
	src := readNodeSource(t, "installer.ts")
	for _, want := range []string{
		"const LOG_LINES = 300;",
		"const POLL_MS = 250;",
		"const ANSI = /\\x1b\\[[0-9;?]*[ -/]*[@-~]|\\x1b\\][^\\x07]*(\\x07|\\x1b\\\\)|\\r/g;",
		"if (/error|fail|cannot|can't|unable|denied|not |no build|needs|damaged|mismatch|unsupported|refused|timed out/i.test(lines[i])) return lines[i];",
		"if (/supported-countries|not available in your (country|region)|unsupported (country|region)/i.test(log)) return 'region';",
		"if (/no space left|ENOSPC|disk (is )?full/i.test(log)) return 'disk';",
		"if (/checksum|damaged|sha-?256 mismatch/i.test(log)) return 'checksum';",
		"/could not resolve|couldn't resolve|failed to connect|connection (refused|reset|timed out)|cannot reach|download failed|ENOTFOUND|ECONNRESET|ECONNREFUSED|ETIMEDOUT|EAI_AGAIN|ENETUNREACH|SSL|certificate|fetch failed|network|proxy|Operation timed out|HTTP (4|5)\\d\\d|returned error: (4|5)\\d\\d/i.test(",
		"if (/permission denied|EACCES|EPERM|operation not permitted|read-only file system/i.test(log)) return 'permission';",
		"if (/needs (curl|tar|bash|unzip)|command not found|neither is installed|is required/i.test(log)) return 'needs';",
		"if (st.mtimeMs >= since - 2_000 || st.ctimeMs >= since - 2_000) best = Math.max(best, st.size);",
		"script = await fetchText(spec.script, 60_000);",
		"const size = spec.size ? await withTimeout(spec.size(), 10_000, null) : null;",
		"env.TERM = 'dumb';",
		"env.NONINTERACTIVE = '1';",
		"onProgress(p >= 0.999 ? { step: 'install', progress: 1 } : { step: 'download', progress: p });",
		"const timeoutMs = spec.timeoutMs ?? 10 * 60_000;",
		"return fail(why.replace(/^hc: /, ''));",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("installer.ts changed: %q gone", want)
		}
	}
}
