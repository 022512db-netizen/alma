//go:build linux && (amd64 || arm64)

package linux

import (
	"os"
	"strings"
	"sync"

	"github.com/ebitengine/purego"

	"github.com/egoist/mygo/internal/platform"
)

// GLib reports what WebKit cannot recover from with g_error ("Unable to
// fork a new child process: …") or a failed g_assert, then aborts. The
// app started from a launcher has no terminal, so that text went nowhere
// and the crash log held only Go's SIGABRT trace (alma-releases#548).
// The default log handler and printerr handler are wrapped here: the
// message still goes to stderr as before, and to platform.NativeLog,
// which the app writes to its logs before the abort.

// GLogLevelFlags
const (
	gLogFlagFatal     = 1 << 1
	gLogLevelError    = 1 << 2
	gLogLevelCritical = 1 << 3
	gLogLevelWarning  = 1 << 4
	gLogLevelMessage  = 1 << 5
)

var (
	glibLogOnce        sync.Once
	gLogDefaultHandler func(domain, level, msg, data ptr)
)

func initGLibLog() {
	glibLogOnce.Do(func() {
		var setDefault func(fn, data ptr) ptr
		if bind(libGLib, &setDefault, "g_log_set_default_handler") &&
			bind(libGLib, &gLogDefaultHandler, "g_log_default_handler") {
			setDefault(purego.NewCallback(glibLogHandler), 0)
		}
		var setPrinterr func(fn ptr) ptr
		if bind(libGLib, &setPrinterr, "g_set_printerr_handler") {
			setPrinterr(purego.NewCallback(glibPrinterr))
		}
	})
}

// glibLogHandler is a GLogFunc (domain, level, message, user_data).
// The message is passed on first: GLib's default handler itself aborts on
// an error (g_log_structured_array with a fatal level) and never returns.
func glibLogHandler(domain, level, msg, data ptr) {
	lv := uint32(level)
	if d, m := goStr(domain), goStr(msg); gdkDisplayLost(d, lv, m) {
		// GDK calls _exit(1) as this returns: write it down first.
		platform.NativeLog(true, glibLogText(d, lv, m))
		platform.DisplayLost()
	} else if lv&(gLogLevelError|gLogLevelCritical|gLogLevelWarning) != 0 {
		fatal := lv&(gLogLevelError|gLogFlagFatal) != 0
		platform.NativeLog(fatal, glibLogText(goStr(domain), lv, goStr(msg)))
	}
	gLogDefaultHandler(domain, level, msg, data)
}

func glibLogText(domain string, level uint32, msg string) string {
	kind := "WARNING"
	switch {
	case level&gLogLevelError != 0:
		kind = "ERROR"
	case level&gLogLevelCritical != 0:
		kind = "CRITICAL"
	case level&(gLogLevelWarning|gLogLevelMessage) == gLogLevelMessage:
		kind = "Message"
	}
	if domain != "" {
		return domain + "-" + kind + ": " + msg
	}
	return kind + ": " + msg
}

// gdkDisplayLost tells GDK 3's last words on Wayland, a g_message just
// before its _exit(1) when the compositor dropped the connection:
// "Error flushing display: Broken pipe", "Error reading events from
// display: …", "Error 32 (Broken pipe) dispatching to Wayland display.".
func gdkDisplayLost(domain string, level uint32, msg string) bool {
	if domain != "Gdk" || level&gLogLevelMessage == 0 {
		return false
	}
	return strings.HasPrefix(msg, "Error flushing display") ||
		strings.HasPrefix(msg, "Error reading events from display") ||
		strings.HasSuffix(msg, "dispatching to Wayland display.")
}

// glibPrinterr is a GPrintFunc: g_printerr's text, which is how a failed
// g_assert says what failed ("**\nGLib-GIO:ERROR:gsubprocess.c:…") before
// it aborts.
func glibPrinterr(s ptr) {
	text := goStr(s)
	_, _ = os.Stderr.WriteString(text)
	if t := strings.TrimSpace(strings.TrimPrefix(text, "**\n")); t != "" {
		platform.NativeLog(glibPrinterrFatal(t), t)
	}
}

// glibPrinterrFatal: g_assertion_message prints "domain:ERROR:file:line:…".
func glibPrinterrFatal(t string) bool { return strings.Contains(t, "ERROR:") }
