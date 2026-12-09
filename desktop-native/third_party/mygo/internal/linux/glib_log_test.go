//go:build linux && (amd64 || arm64)

package linux

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/internal/platform"
)

func TestGLibLogText(t *testing.T) {
	if got := glibLogText("GLib-GIO", gLogLevelError|gLogFlagFatal, "Unable to fork a new child process: Resource temporarily unavailable"); got != "GLib-GIO-ERROR: Unable to fork a new child process: Resource temporarily unavailable" {
		t.Error(got)
	}
	if got := glibLogText("", gLogLevelWarning, "x"); got != "WARNING: x" {
		t.Error(got)
	}
	if got := glibLogText("Gtk", gLogLevelCritical, "y"); got != "Gtk-CRITICAL: y" {
		t.Error(got)
	}
	if !glibPrinterrFatal("GLib-GIO:ERROR:gsubprocess.c:415:initable_init: assertion failed: (success == (self->pid != 0))") {
		t.Error("an assertion is fatal")
	}
	if glibPrinterrFatal("some usage text") {
		t.Error("plain printerr is not fatal")
	}
}

// TestGLibLogReachesNativeLog runs itself in a child that loads GLib,
// wraps its handlers, logs a critical and then fails an assertion, which
// aborts the child: both messages must have reached platform.NativeLog,
// the assertion as fatal, before the abort.
func TestGLibLogReachesNativeLog(t *testing.T) {
	if out := os.Getenv("MYGO_GLIB_LOG_CHILD"); out != "" {
		if err := load(); err != nil {
			os.Exit(3)
		}
		f, err := os.Create(out)
		if err != nil {
			os.Exit(4)
		}
		platform.SetNativeLog(func(fatal bool, msg string) {
			fmt.Fprintf(f, "%v|%s\n", fatal, msg)
		})
		platform.SetDisplayLost(func() { fmt.Fprintf(f, "display lost\n") })
		initGLibLog()
		var warn func(domain, fn, expr *byte)
		var assert func(domain, file *byte, line int32, fn, msg *byte)
		mustBind(libGLib, &warn, "g_return_if_fail_warning")
		mustBind(libGLib, &assert, "g_assertion_message")
		var glog func(domain *byte, level int32, format *byte)
		mustBind(libGLib, &glog, "g_log")
		warn(cs("Test"), cs("probe"), cs("x != NULL"))
		if os.Getenv("MYGO_GLIB_LOG_MODE") == "error" {
			// as WebKit's ProcessLauncher does when the spawn fails
			glog(cs("WebKit"), gLogLevelError|gLogFlagFatal, cs("Unable to fork a new child process: Resource temporarily unavailable"))
		}
		if os.Getenv("MYGO_GLIB_LOG_MODE") == "gdk" {
			// GDK 3 on Wayland, just before its _exit(1)
			glog(cs("Gdk"), gLogLevelMessage, cs("Error flushing display: Broken pipe"))
			glog(cs("Gdk"), gLogLevelMessage, cs("some other message"))
		}
		assert(cs("GLib-GIO"), cs("gsubprocess.c"), 415, cs("initable_init"), cs("assertion failed: (success == (self->pid != 0))"))
		os.Exit(0) // not reached
	}
	run := func(mode string) (string, string) {
		out := filepath.Join(t.TempDir(), "log")
		cmd := exec.Command(os.Args[0], "-test.run=^TestGLibLogReachesNativeLog$")
		cmd.Env = append(os.Environ(), "MYGO_GLIB_LOG_CHILD="+out, "MYGO_GLIB_LOG_MODE="+mode)
		stderr, err := cmd.CombinedOutput()
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() == 3 {
			t.Skip("no GLib here")
		}
		if err == nil {
			t.Fatalf("the child did not abort: %s", stderr)
		}
		b, _ := os.ReadFile(out)
		return string(b), string(stderr)
	}
	got, stderr := run("assert")
	if !strings.Contains(got, "false|Test-CRITICAL: probe: assertion 'x != NULL' failed") {
		t.Errorf("critical missing:\n%s", got)
	}
	if !strings.Contains(got, "true|GLib-GIO:ERROR:gsubprocess.c:415:initable_init: assertion failed") {
		t.Errorf("fatal assertion missing:\n%s", got)
	}
	if !strings.Contains(stderr, "gsubprocess.c:415") {
		t.Errorf("stderr lost the assertion:\n%s", stderr)
	}
	got, stderr = run("error")
	if !strings.Contains(got, "true|WebKit-ERROR: Unable to fork a new child process: Resource temporarily unavailable") {
		t.Errorf("g_error missing:\n%s", got)
	}
	if !strings.Contains(stderr, "Unable to fork") {
		t.Errorf("stderr lost the g_error:\n%s", stderr)
	}
	if strings.Contains(got, "display lost") {
		t.Errorf("display lost without GDK saying so:\n%s", got)
	}
	got, stderr = run("gdk")
	if !strings.Contains(got, "true|Gdk-Message: Error flushing display: Broken pipe\ndisplay lost\n") {
		t.Errorf("GDK's last words missing:\n%s", got)
	}
	if strings.Contains(got, "some other message") || strings.Count(got, "display lost") != 1 {
		t.Errorf("another GDK message taken for a lost display:\n%s", got)
	}
	if !strings.Contains(stderr, "Error flushing display") {
		t.Errorf("stderr lost GDK's message:\n%s", stderr)
	}
}

func TestGdkDisplayLost(t *testing.T) {
	for _, m := range []string{"Error flushing display: Broken pipe", "Error reading events from display: Connection reset by peer", "Error 32 (Broken pipe) dispatching to Wayland display."} {
		if !gdkDisplayLost("Gdk", gLogLevelMessage, m) {
			t.Errorf("%q not taken for a lost display", m)
		}
		if gdkDisplayLost("Gtk", gLogLevelMessage, m) || gdkDisplayLost("Gdk", gLogLevelWarning, m) {
			t.Errorf("%q: another domain or level taken for a lost display", m)
		}
	}
	if gdkDisplayLost("Gdk", gLogLevelMessage, "Error 71 (Protocol error) dispatching") {
		t.Error("a partial message taken for a lost display")
	}
	if got := glibLogText("Gdk", gLogLevelMessage, "z"); got != "Gdk-Message: z" {
		t.Error(got)
	}
}
